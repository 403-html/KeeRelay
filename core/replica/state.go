// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"cmp"
	"slices"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/vault"
)

// StateVersion is the version of the state format.
const StateVersion = 1

// maxSeen is the most digests in State.Seen. A hostile server must not
// push out old digests in a short time.
const maxSeen = 10000

// State is the sync state of the linked database. It has digests, UUIDs
// and choices only. The snapshots are encrypted KDBX files.
type State struct {
	Version int `json:"version"`
	// Server is the address of the server that has the base revision.
	Server string `json:"server"`
	// Database is the path at the last sync. It finds a changed config.
	Database string `json:"database"`
	// Base is the common ancestor of the local and the remote database.
	Base         Synced `json:"base"`
	Acknowledged uint64 `json:"acknowledged"`
	// AckDevice is the device that acknowledged the revision.
	AckDevice string `json:"ack_device,omitempty"`
	// Seen has the digests of the last common ancestors. A server that
	// sends one of them again goes back to old data.
	Seen []string `json:"seen,omitempty"`
	// Sent has the digests of uploads without a recorded result. After the
	// next common ancestor, they are in Abandoned.
	Sent      []string `json:"sent,omitempty"`
	Abandoned []string `json:"abandoned,omitempty"`
	// Uploading is the digest of an upload without a recorded result.
	Uploading string `json:"uploading,omitempty"`
	// Merging is a merge that possibly did not replace the local file yet.
	Merging  *Merging  `json:"merging,omitempty"`
	Conflict *Conflict `json:"conflict,omitempty"`
	// Received is the digest of the last data that replaced the local file
	// without a merge.
	Received string `json:"received,omitempty"`
	// Replaced has the times of the last unchecked downloads.
	Replaced []time.Time `json:"replaced,omitempty"`
	// Stopped means that there were too many unchecked downloads.
	Stopped bool `json:"stopped,omitempty"`
	// Written is the last replacement of the local file by a sync.
	Written *Written `json:"written,omitempty"`
}

// Written records a replacement of the local file. An app that did not
// reload the file can save the old data again.
type Written struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// Merging records a merge before it replaces the local database.
type Merging struct {
	ResultSHA256 string `json:"result_sha256"`
	Remote       Synced `json:"remote"`
}

// Snapshots returns the digests of the snapshots that the state needs.
func (state State) Snapshots() map[string]bool {
	needed := map[string]bool{state.Base.SHA256: true, state.Uploading: true}
	if state.Merging != nil {
		needed[state.Merging.Remote.SHA256] = true
	}
	if state.Conflict != nil {
		needed[state.Conflict.Remote.SHA256] = true
	}
	if state.Written != nil {
		needed[state.Written.Old], needed[state.Written.New] = true, true
	}
	delete(needed, "")
	return needed
}

// Advance returns the state with a new common ancestor. All records of
// older operations end here.
func (state State) Advance(base Synced) State {
	state.Abandoned = append(slices.Clone(state.Abandoned), state.Sent...)
	state.Abandoned = state.Abandoned[max(0, len(state.Abandoned)-maxSeen):]
	state.Sent = nil
	// An older client did not record its common ancestor in Seen.
	for _, sha := range []string{state.Base.SHA256, base.SHA256} {
		if sha != "" {
			state = state.Forget(sha)
			state.Seen = append(state.Seen, sha)
		}
	}
	state.Seen = state.Seen[max(0, len(state.Seen)-maxSeen):]
	state.Base = base
	state.Uploading, state.Merging, state.Conflict = "", nil, nil
	return state
}

// Send records an upload before it starts.
func (state State) Send(sha string) State {
	state.Uploading = sha
	state.Sent = append(without(state.Sent, sha), sha)
	return state
}

// Last is the digest of the last data that this device synced. Before the
// first revision, it is the data of the first upload. It can be empty.
func (state State) Last() string {
	return cmp.Or(state.Base.SHA256, state.Uploading)
}

// Forget returns the state without a digest of old data. The user uses it
// to accept a restored revision.
func (state State) Forget(sha string) State {
	state.Seen, state.Abandoned = without(state.Seen, sha), without(state.Abandoned, sha)
	return state
}

func without(list []string, sha string) []string {
	var rest []string
	for _, old := range list {
		if old != sha {
			rest = append(rest, old)
		}
	}
	return rest
}

// IsOld reports if a new revision with this data goes back to data that
// the device had before. The server possibly hid that it got an upload.
func (state State) IsOld(sha string) bool {
	return state.HasSeen(sha) || slices.Contains(state.Abandoned, sha)
}

// HasSeen reports if the data was a common ancestor before.
func (state State) HasSeen(sha string) bool {
	return slices.Contains(state.Seen, sha)
}

// Recover completes the records of a sync that stopped early, for
// example after a crash or after a lost response of the server.
func (state State) Recover(localSHA string, revs []vault.Revision) State {
	if merging := state.Merging; merging != nil {
		state.Merging = nil
		if merging.ResultSHA256 == localSHA {
			state = state.Advance(merging.Remote)
		}
	}
	if state.Uploading == "" {
		return state
	}
	var sent []vault.Revision
	for _, rev := range revs {
		if rev.SHA256 == state.Uploading && rev.Number > state.Base.Revision {
			sent = append(sent, rev)
		}
	}
	if rev, ok := vault.Latest(sent); ok {
		return state.Advance(SyncedOf(rev))
	}
	return state
}

// Conflict is a merge that waits for the choices of the user.
// It is valid only for the two databases that it names.
type Conflict struct {
	LocalSHA256 string                  `json:"local_sha256"`
	Remote      Synced                  `json:"remote"`
	Items       []merge.Conflict        `json:"items"`
	Choices     map[string]merge.Choice `json:"choices"`
	// Shown is true after the user saw both versions of all items.
	Shown bool `json:"shown,omitempty"`
}

// Matches reports if the conflict is about these two databases.
func (conflict Conflict) Matches(localSHA string, remote Synced) bool {
	return conflict.LocalSHA256 == localSHA && conflict.Remote == remote
}

// Open returns the keys of the conflicts without a choice.
func (conflict Conflict) Open() []string {
	var keys []string
	for _, item := range conflict.Items {
		if key := KeyOf(item); conflict.Choices[key] == "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// Has reports if there is a conflict with the key.
func (conflict Conflict) Has(key string) bool {
	for _, item := range conflict.Items {
		if KeyOf(item) == key {
			return true
		}
	}
	return false
}

// KeyOf returns the key of a conflict in the merge resolutions.
func KeyOf(item merge.Conflict) string {
	if item.Object == merge.ObjMeta {
		return merge.MetaKey
	}
	return item.UUID
}

// Blocking returns the conflicts that need a choice of the user.
// A group with kept children always stays, so it needs no choice.
func Blocking(plan merge.Plan) []merge.Conflict {
	var items []merge.Conflict
	for _, item := range plan.Conflicts {
		if item.Resolution == merge.Unresolved && item.Kind != merge.DeleteNonEmpty {
			items = append(items, item)
		}
	}
	return items
}

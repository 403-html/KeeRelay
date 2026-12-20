// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"fmt"
	"testing"
)

// wantSeen checks which digests the state remembers.
func wantSeen(t *testing.T, state State, want map[string]bool) {
	t.Helper()
	for sha, seen := range want {
		if state.HasSeen(sha) != seen {
			t.Errorf("digest %q: seen %v, want %v", sha, !seen, seen)
		}
	}
}

func TestLast(t *testing.T) {
	var state State
	if state.Last() != "" {
		t.Fatal("an empty state has data")
	}
	state.Uploading = "first"
	if state.Last() != "first" {
		t.Fatal("the first upload is not the last data")
	}
	if state = state.Advance(Synced{Revision: 1, SHA256: "base"}); state.Last() != "base" {
		t.Fatal("the common ancestor is not the last data")
	}
}

func TestSeen(t *testing.T) {
	var state State
	for i := range maxSeen {
		state.Seen = append(state.Seen, fmt.Sprint(i))
	}
	state = state.Advance(Synced{Revision: 1, SHA256: fmt.Sprint(maxSeen)})
	wantSeen(t, state, map[string]bool{"0": false, "1": true, fmt.Sprint(maxSeen): true, "": false})
	if len(state.Seen) != maxSeen {
		t.Fatalf("%d digests, want %d", len(state.Seen), maxSeen)
	}
	old := state
	state = state.Forget("1")
	wantSeen(t, state, map[string]bool{"1": false, "2": true})
	wantSeen(t, old, map[string]bool{"1": true})
	state = state.Advance(Synced{SHA256: "2"})
	if len(state.Seen) != maxSeen-1 || state.Seen[len(state.Seen)-1] != "2" {
		t.Fatal("a digest is there more than one time")
	}
}

// TestAbandonedUpload checks an upload that the server said had failed.
func TestAbandonedUpload(t *testing.T) {
	state := State{}.Send("one").Send("two").Send("one")
	if state.Uploading != "one" || len(state.Sent) != 2 {
		t.Fatalf("state %+v", state)
	}
	// The result is not clear yet, so the revision can still be good.
	if state.IsOld("two") {
		t.Error("a possible upload is old data")
	}
	state = state.Advance(Synced{Revision: 1, SHA256: "one"})
	for sha, want := range map[string]bool{"one": true, "two": true, "three": false} {
		if state.IsOld(sha) != want {
			t.Errorf("%s: old %t, want %t", sha, !want, want)
		}
	}
	if len(state.Sent) != 0 || state.HasSeen("two") || len(state.Abandoned) != 1 {
		t.Errorf("state %+v", state)
	}
	if state.Forget("two").IsOld("two") {
		t.Error("the user accepted the data")
	}
}

func TestAbandonedLimit(t *testing.T) {
	state := State{Abandoned: []string{"two"}}
	for i := range maxSeen {
		state.Sent = append(state.Sent, fmt.Sprint(i))
	}
	state = state.Advance(Synced{Revision: 2, SHA256: "last"})
	if len(state.Abandoned) != maxSeen || state.IsOld("two") {
		t.Errorf("%d digests, want %d", len(state.Abandoned), maxSeen)
	}
}

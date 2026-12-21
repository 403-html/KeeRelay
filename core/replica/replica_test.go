// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica_test

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

func rev(number uint64, sha string) vault.Revision {
	return vault.Revision{Number: number, SHA256: sha}
}

func TestDecide(t *testing.T) {
	base := replica.Synced{Revision: 2, SHA256: "base"}
	for name, test := range map[string]struct {
		base   replica.Synced
		local  string
		latest vault.Revision
		want   replica.Operation
		err    error
	}{
		"no change":                {base, "base", rev(2, "base"), replica.None, nil},
		"local change":             {base, "local", rev(2, "base"), replica.Upload, nil},
		"remote change":            {base, "base", rev(3, "remote"), replica.Download, nil},
		"both change":              {base, "local", rev(3, "remote"), replica.Merge, nil},
		"same change":              {base, "same", rev(3, "same"), replica.Adopt, nil},
		"restored base":            {base, "base", rev(4, "base"), replica.Adopt, nil},
		"restored base, local":     {base, "local", rev(4, "base"), replica.Upload, nil},
		"empty vault":              {replica.Synced{}, "local", rev(0, ""), replica.Upload, nil},
		"first upload is complete": {replica.Synced{}, "local", rev(1, "local"), replica.Adopt, nil},
		"unknown ancestor":         {replica.Synced{}, "local", rev(1, "remote"), "", replica.ErrNoAncestor},
		"vault is gone":            {base, "base", rev(0, ""), "", replica.ErrRemoteReset},
		"older vault":              {base, "base", rev(1, "base"), "", replica.ErrRemoteReset},
		"replaced revision":        {base, "base", rev(2, "other"), "", replica.ErrRemoteReset},
	} {
		got, err := replica.Decide(test.base, test.local, test.latest)
		if got != test.want || !errors.Is(err, test.err) {
			t.Errorf("%s: %q, %v, want %q, %v", name, got, err, test.want, test.err)
		}
	}
}

func TestRecover(t *testing.T) {
	base := replica.Synced{Revision: 2, SHA256: "base"}
	remote := replica.Synced{Revision: 3, SHA256: "remote"}
	merging := replica.State{Base: base, Merging: &replica.Merging{ResultSHA256: "merged", Remote: remote}}
	uploading := replica.State{Base: base, Uploading: "sent"}
	for name, test := range map[string]struct {
		state     replica.State
		local     string
		revs      []vault.Revision
		want      replica.Synced
		uploading string
	}{
		"merge is complete":   {merging, "merged", nil, remote, ""},
		"merge did not start": {merging, "local", nil, base, ""},
		"upload arrived":      {uploading, "x", []vault.Revision{rev(3, "sent"), rev(4, "y")}, replica.Synced{Revision: 3, SHA256: "sent"}, ""},
		"upload is missing":   {uploading, "x", []vault.Revision{rev(3, "y")}, base, "sent"},
		"same data before":    {uploading, "x", []vault.Revision{rev(1, "sent"), rev(2, "sent")}, base, "sent"},
	} {
		got := test.state.Recover(test.local, test.revs)
		if got.Base != test.want || got.Merging != nil || got.Uploading != test.uploading {
			t.Errorf("%s: %+v, want base %+v", name, got, test.want)
		}
	}
}

func TestSnapshots(t *testing.T) {
	state := replica.State{Base: replica.Synced{SHA256: "base"}}
	state.Uploading = "sent"
	state.Merging = &replica.Merging{Remote: replica.Synced{SHA256: "merging"}}
	state.Conflict = &replica.Conflict{Remote: replica.Synced{SHA256: "conflict"}}
	state.Written = &replica.Written{Old: "old", New: "written"}
	got := slices.Sorted(maps.Keys(state.Snapshots()))
	if !slices.Equal(got, []string{"base", "conflict", "merging", "old", "sent", "written"}) {
		t.Fatalf("snapshots %v", got)
	}
	// The record of the last replacement stays after the advance.
	state = state.Advance(replica.Synced{SHA256: "new"})
	if got := slices.Sorted(maps.Keys(state.Snapshots())); !slices.Equal(got, []string{"new", "old", "written"}) {
		t.Fatalf("snapshots %v after the advance", got)
	}
}

func TestConflict(t *testing.T) {
	remote := replica.Synced{Revision: 3, SHA256: "remote"}
	conflict := replica.Conflict{
		LocalSHA256: "local", Remote: remote,
		Items:   []merge.Conflict{{Object: merge.ObjMeta}, {Object: merge.ObjEntry, UUID: "aa"}},
		Choices: map[string]merge.Choice{"aa": merge.ChoiceLocal},
	}
	if !conflict.Matches("local", remote) || conflict.Matches("other", remote) || conflict.Matches("local", replica.Synced{}) {
		t.Error("Matches() is wrong")
	}
	if open := conflict.Open(); !slices.Equal(open, []string{merge.MetaKey}) {
		t.Errorf("open conflicts %v, want meta", open)
	}
	if !conflict.Has("aa") || !conflict.Has(merge.MetaKey) || conflict.Has("bb") {
		t.Error("Has() is wrong")
	}
}

func TestBlocking(t *testing.T) {
	plan := merge.Plan{Conflicts: []merge.Conflict{
		{UUID: "aa", Kind: merge.ModifyModify, Resolution: merge.Unresolved},
		{UUID: "bb", Kind: merge.ModifyModify, Resolution: string(merge.ChoiceLocal)},
		{UUID: "cc", Kind: merge.DeleteNonEmpty, Resolution: merge.Unresolved},
	}}
	if items := replica.Blocking(plan); len(items) != 1 || items[0].UUID != "aa" {
		t.Fatalf("blocking conflicts %+v, want aa", items)
	}
}

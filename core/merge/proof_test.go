// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// These tests kill the mutants of the merge rules. See make mutation.
const (
	uuidXray  = 0x05
	uuidRomeo = 0x30
	shortKey  = "50"
	oneField  = "for 1 fields"
)

// conflictSides returns sides that both edit the Title field differently.
// Local is newer than remote.
func conflictSides(t *testing.T) (*gkp.Database, *gkp.Database, *gkp.Database) {
	t.Helper()
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	start := time.Now().Truncate(time.Second)
	firstEntry(local).Values[0].Value.Content = "local"
	firstEntry(local).Times.LastModificationTime.Time = start.Add(time.Hour)
	firstEntry(remote).Values[0].Value.Content = "remote"
	firstEntry(remote).Times.LastModificationTime.Time = start.Add(time.Minute)
	return base, local, remote
}

// TestConflictChoiceKeepsSide checks the field and the time of each choice.
func TestConflictChoiceKeepsSide(t *testing.T) {
	base, local, remote := conflictSides(t)
	for choice, side := range map[merge.Choice]*gkp.Database{merge.ChoiceLocal: local, merge.ChoiceRemote: remote} {
		id := hexUUID(firstEntry(base))
		opts := merge.Options{Resolutions: map[string]merge.Choice{id: choice}}
		res, err := merge.Merge(base, local, remote, opts)
		if err != nil {
			t.Fatal(err)
		}
		merged, want := firstEntry(res.Database), firstEntry(side)
		if merged.GetTitle() != want.GetTitle() {
			t.Errorf("choice %s: title %q, want %q", choice, merged.GetTitle(), want.GetTitle())
		}
		if len(res.Plan.Conflicts) != 1 || !strings.Contains(res.Plan.Conflicts[0].Outcome, oneField) {
			t.Errorf("choice %s: conflicts %+v, want one for one field", choice, res.Plan.Conflicts)
		}
		if choice == merge.ChoiceLocal && !merged.Times.LastModificationTime.Time.Equal(want.Times.LastModificationTime.Time) {
			t.Errorf("choice %s: the time is not the time of the chosen side", choice)
		}
	}
}

// TestNewEntryHasNoHistory checks that a new entry gets no empty history.
func TestNewEntryHasNoHistory(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	root := &remote.Content.Root.Groups[0]
	root.Entries = append(root.Entries, titled("new"))
	res := mustMerge(t, base, local, remote)
	for _, entry := range res.Database.Content.Root.Groups[0].Entries {
		if len(entry.Histories) != 0 {
			t.Fatalf("entry %q has %d histories, want none", entry.GetTitle(), len(entry.Histories))
		}
	}
}

// TestPatchEqualToRemoteGetsRemoteTime checks a patched entry that is
// the same as remote. It gets the time of remote.
func TestPatchEqualToRemoteGetsRemoteTime(t *testing.T) {
	base := fieldsBase("Title", "UserName")
	local, remote := copyDB(t, base), copyDB(t, base)
	start := time.Now().Truncate(time.Second)
	firstEntry(local).Values[0].Value.Content = "same"
	firstEntry(local).Times.LastModificationTime.Time = start.Add(time.Hour)
	firstEntry(remote).Values[0].Value.Content = "same"
	firstEntry(remote).Values[1].Value.Content = "remote"
	firstEntry(remote).Times.LastModificationTime.Time = start.Add(time.Minute)
	res := mustMerge(t, base, local, remote)
	if !firstEntry(res.Database).Times.LastModificationTime.Time.Equal(start.Add(time.Minute)) {
		t.Fatal("the patched entry does not have the time of remote")
	}
	if len(res.Plan.Conflicts) != 0 {
		t.Fatal("the same edit on both sides is a conflict")
	}
}

// TestPatchAddsFirstField checks a remote new field at index 0.
func TestPatchAddsFirstField(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[0].Value.Content = "edited"
	added := gkp.ValueData{Key: "Notes", Value: gkp.V{Content: "remote"}}
	firstEntry(remote).Values = append([]gkp.ValueData{added}, firstEntry(remote).Values...)
	merged := firstEntry(mustMerge(t, base, local, remote).Database)
	if len(merged.Values) != 2 || merged.GetContent("Notes") != "remote" {
		t.Fatalf("merged fields %+v, want the remote notes", merged.Values)
	}
}

// moveSides returns sides where local moves the entry into P. Remote
// moves it into Q, unless remoteStays is true.
func moveSides(t *testing.T, remoteStays bool) (*gkp.Database, *gkp.Database, *gkp.Database) {
	t.Helper()
	base := fieldsBase("Title")
	root := &base.Content.Root.Groups[0]
	root.Groups = []gkp.Group{newGroup("P", uuidPapa), newGroup("Q", uuidQuebec)}
	local, remote := copyDB(t, base), copyDB(t, base)
	moveFirst(local, 0)
	if !remoteStays {
		moveFirst(remote, 1)
	}
	return base, local, remote
}

func moveFirst(db *gkp.Database, group int) {
	root := &db.Content.Root.Groups[0]
	root.Groups[group].Entries = []gkp.Entry{root.Entries[0]}
	root.Entries = nil
}

// TestMoveRules checks a one-sided move and a move on both sides.
func TestMoveRules(t *testing.T) {
	base, local, remote := moveSides(t, true)
	res := mustMerge(t, base, local, remote)
	if len(res.Plan.Conflicts) != 0 || len(res.Database.Content.Root.Groups[0].Groups[0].Entries) != 1 {
		t.Fatal("a local move is not applied without a conflict")
	}
	base, local, remote = moveSides(t, false)
	res = mustMerge(t, base, local, remote)
	if !hasConflict(res.Plan, merge.MoveMove) {
		t.Fatal("no move_move conflict for a move on both sides")
	}
}

// TestShortKeyIsRejected checks that a short key never matches a conflict.
func TestShortKeyIsRejected(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("P", uuidPapa)}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	remote.Content.Root.Groups[0].Groups[0].Entries = []gkp.Entry{titled("new")}
	opts := merge.Options{Resolutions: map[string]merge.Choice{shortKey: merge.ChoiceLocal}}
	if _, err := merge.Merge(base, local, remote, opts); !errors.Is(err, merge.ErrResolve) {
		t.Fatalf("err %v, want ErrResolve", err)
	}
}

// TestKeepDeletedChain checks a chain of three deleted groups.
func TestKeepDeletedChain(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	romeo, papa := newGroup("R", uuidRomeo), newGroup("P", uuidPapa)
	papa.Groups = []gkp.Group{newGroup("Q", uuidQuebec)}
	romeo.Groups = []gkp.Group{papa}
	base.Content.Root.Groups[0].Groups = []gkp.Group{romeo}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	remote.Content.Root.Groups[0].Groups[0].Groups[0].Groups[0].Entries = []gkp.Entry{titled("new")}
	root := &mustMerge(t, base, local, remote).Database.Content.Root.Groups[0]
	if findGroup(root, "R") == nil || findGroup(root, "P") == nil || findGroup(root, "Q") == nil {
		t.Fatal("a deleted group in the chain is not kept")
	}
}

// TestBadRefInDeletedEntry checks a missing binary in an entry that the
// output does not have.
func TestBadRefInDeletedEntry(t *testing.T) {
	base := fieldsBase("Title")
	ref := gkp.BinaryReference{Name: "file"}
	ref.Value.ID = missingRef
	firstEntry(base).Binaries = []gkp.BinaryReference{ref}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Entries = nil
	remote.Content.Root.Groups[0].Entries = nil
	if _, err := merge.Merge(base, local, remote, merge.Options{}); !errors.Is(err, merge.ErrStructure) {
		t.Fatalf("err %v, want ErrStructure", err)
	}
}

func hexUUID(entry *gkp.Entry) string {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, 2*len(entry.UUID))
	for _, value := range entry.UUID {
		out = append(out, hexDigits[value>>4], hexDigits[value&0x0f])
	}
	return string(out)
}

// TestCycleWithNewGroup checks a cycle with a group that is not in base.
// Both sides add X. Local puts X in A. Remote puts A in X.
func TestCycleWithNewGroup(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("A", uuidAlpha)}
	local, remote := copyDB(t, base), copyDB(t, base)
	xray := newGroup("X", uuidXray)
	xray.Entries = []gkp.Entry{titled("new")}
	localRoot := &local.Content.Root.Groups[0]
	localRoot.Groups[0].Groups = []gkp.Group{xray}
	remoteRoot := &remote.Content.Root.Groups[0]
	xray.Groups = []gkp.Group{remoteRoot.Groups[0]}
	remoteRoot.Groups = []gkp.Group{xray}
	root := &mustMerge(t, base, local, remote).Database.Content.Root.Groups[0]
	if findGroup(root, "A") == nil || findGroup(root, "X") == nil {
		t.Fatal("a group of the cycle is not in the output")
	}
}

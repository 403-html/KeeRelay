// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"

	"github.com/403-html/keerelay/core/merge"
)

// These tests reach the merge rules that only the app tests reached.

func titles(entries []gkp.Entry) []string {
	out := make([]string, 0, len(entries))
	for i := range entries {
		out = append(out, entries[i].GetTitle())
	}
	return out
}

// TestAddSameOnBoth checks an equal and a different add on both sides.
func TestAddSameOnBoth(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	added, twin := titled("added"), titled("added")
	twin.UUID, twin.Times = added.UUID, added.Times
	local.Content.Root.Groups[0].Entries = append(local.Content.Root.Groups[0].Entries, added)
	remote.Content.Root.Groups[0].Entries = append(remote.Content.Root.Groups[0].Entries, twin)
	if res := mustMerge(t, base, local, remote); len(res.Plan.Conflicts) != 0 {
		t.Fatal("the same add on both sides is a conflict")
	}
	remote.Content.Root.Groups[0].Entries[1].Values[0].Value.Content = "other"
	if res := mustMerge(t, base, local, remote); !hasConflict(res.Plan, merge.AddAdd) {
		t.Fatal("a different add on both sides is not an add_add conflict")
	}
}

// TestMovedEntryGoesLast checks the order in a group after a remote move.
// The entries of local keep their order before the moved entry.
func TestMovedEntryGoesLast(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	group := newGroup("G", uuidGolf)
	group.Entries = []gkp.Entry{titled("first"), titled("second")}
	root := &base.Content.Root.Groups[0]
	root.Entries = []gkp.Entry{titled("moved")}
	root.Groups = []gkp.Group{group}
	local, remote := copyDB(t, base), copyDB(t, base)
	remoteRoot := &remote.Content.Root.Groups[0]
	remoteGroup := &remoteRoot.Groups[0]
	remoteGroup.Entries = append([]gkp.Entry{remoteRoot.Entries[0]}, remoteGroup.Entries...)
	remoteRoot.Entries = nil
	merged := mustMerge(t, base, local, remote).Database.Content.Root.Groups[0].Groups[0].Entries
	got := titles(merged)
	if len(got) != 3 || got[0] != "first" || got[1] != "second" || got[2] != "moved" {
		t.Fatalf("order %v, want first, second, moved", got)
	}
}

// deleteModifySides returns sides where local deletes the entry and
// remote edits it and moves it into G.
func deleteModifySides(t *testing.T) (*gkp.Database, *gkp.Database, *gkp.Database) {
	t.Helper()
	base := fieldsBase("Title")
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Entries = nil
	firstEntry(remote).Values[0].Value.Content = "edited"
	moveFirst(remote, 0)
	return base, local, remote
}

// TestDeleteModify checks both choices for a delete and an edit.
func TestDeleteModify(t *testing.T) {
	base, local, remote := deleteModifySides(t)
	res := mustMerge(t, base, local, remote)
	group := &res.Database.Content.Root.Groups[0].Groups[0]
	if len(group.Entries) != 1 || !hasConflict(res.Plan, merge.DeleteModify) {
		t.Fatal("the edited entry is not kept with a delete_modify conflict")
	}
	ops := map[merge.Operation]bool{}
	for _, change := range res.Plan.Changes {
		ops[change.Operation] = true
	}
	if !ops[merge.OpModify] || !ops[merge.OpMove] {
		t.Fatalf("changes %+v, want a modify and a move", res.Plan.Changes)
	}
	id := hexUUID(firstEntry(base))
	opts := merge.Options{Resolutions: map[string]merge.Choice{id: merge.ChoiceLocal}}
	res, err := merge.Merge(base, local, remote, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Database.Content.Root.Groups[0].Groups[0].Entries) != 0 {
		t.Fatal("choice local does not delete the entry")
	}
}

// TestGroupRename checks a rename on one side and on both sides.
func TestGroupRename(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	local, remote := copyDB(t, base), copyDB(t, base)
	remote.Content.Root.Groups[0].Groups[0].Name = "remote"
	res := mustMerge(t, base, local, remote)
	if res.Database.Content.Root.Groups[0].Groups[0].Name != "remote" || len(res.Plan.Conflicts) != 0 {
		t.Fatal("a remote rename is not applied")
	}
	local.Content.Root.Groups[0].Groups[0].Name = "remote"
	if res := mustMerge(t, base, local, remote); len(res.Plan.Conflicts) != 0 {
		t.Fatal("the same rename on both sides is a conflict")
	}
	local.Content.Root.Groups[0].Groups[0].Name = "local"
	if res := mustMerge(t, base, local, remote); !hasConflict(res.Plan, merge.ModifyModify) {
		t.Fatal("a different rename on both sides is not a conflict")
	}
}

func attach(db *gkp.Database, entry *gkp.Entry, name, data string) {
	binary := db.AddBinary([]byte(data))
	entry.Binaries = append(entry.Binaries, binary.CreateReference(name))
}

func attachment(t *testing.T, db *gkp.Database, entry *gkp.Entry, name string) string {
	t.Helper()
	for _, ref := range entry.Binaries {
		if ref.Name == name {
			data, err := db.FindBinary(ref.Value.ID).GetContentBytes()
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
	}
	return ""
}

// TestPatchAttachments checks a remote change, add and delete of files.
func TestPatchAttachments(t *testing.T) {
	base := fieldsBase("Title")
	attach(base, firstEntry(base), "first", "old")
	attach(base, firstEntry(base), "gone", "gone")
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[0].Value.Content = "edited"
	entry := firstEntry(remote)
	entry.Binaries = entry.Binaries[:1]
	entry.Binaries[0].Value.ID = remote.AddBinary([]byte("new")).ID
	attach(remote, entry, "added", "added")
	res := mustMerge(t, base, local, remote)
	merged := firstEntry(res.Database)
	if len(merged.Binaries) != 2 || attachment(t, res.Database, merged, "first") != "new" ||
		attachment(t, res.Database, merged, "added") != "added" {
		t.Fatalf("files %+v, want first=new and added", merged.Binaries)
	}
}

// TestPatchEntryCustomData checks a remote change, add and delete of
// entry custom data.
func TestPatchEntryCustomData(t *testing.T) {
	base := fieldsBase("Title")
	firstEntry(base).CustomData = []gkp.CustomData{
		{Key: "keep", Value: "same"}, {Key: "first", Value: "old"}, {Key: "gone", Value: "x"},
	}
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[0].Value.Content = "edited"
	want := []gkp.CustomData{{Key: "keep", Value: "same"}, {Key: "first", Value: "new"}, {Key: "added", Value: "y"}}
	firstEntry(remote).CustomData = slices.Clone(want)
	custom := firstEntry(mustMerge(t, base, local, remote).Database).CustomData
	if !slices.EqualFunc(custom, want, func(left, right gkp.CustomData) bool {
		return left.Key == right.Key && left.Value == right.Value
	}) {
		t.Fatalf("custom data %+v, want %+v", custom, want)
	}
}

// asKdbx3 returns a KDBX 3.1 copy of db. It moves the binaries into meta.
func asKdbx3(t *testing.T, db *gkp.Database) *gkp.Database {
	t.Helper()
	data, err := json.Marshal(db.Content)
	if err != nil {
		t.Fatal(err)
	}
	out := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion3())
	out.Content = &gkp.DBContent{}
	if err := json.Unmarshal(data, out.Content); err != nil {
		t.Fatal(err)
	}
	pool := out.Content.InnerHeader.Binaries
	out.Content.InnerHeader = nil
	out.Content.Meta.Binaries = nil
	for _, binary := range pool {
		data, err := binary.GetContentBytes()
		if err != nil {
			t.Fatal(err)
		}
		out.AddBinary(data)
	}
	return out
}

// TestCrossFormatAttachment checks a file from a KDBX 3.1 remote.
func TestCrossFormatAttachment(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	attach(remote, firstEntry(remote), "file", "content")
	res := mustMerge(t, base, local, asKdbx3(t, remote))
	merged := firstEntry(res.Database)
	if got := attachment(t, res.Database, merged, "file"); got != "content" {
		t.Fatalf("file content %q, want the remote content", got)
	}
}

// TestBadBinaryIsRejected checks a binary that does not decode.
func TestBadBinaryIsRejected(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	remote := copyDB(t, base)
	remote.Content.InnerHeader.Binaries = gkp.Binaries{{Compressed: wrappers.NewBoolWrapper(true), Content: []byte("bad")}}
	if _, err := merge.Merge(base, copyDB(t, base), remote, merge.Options{}); !errors.Is(err, merge.ErrStructure) {
		t.Fatalf("err %v, want ErrStructure", err)
	}
}

// TestBadRefInHistory checks a missing binary after a good history version.
func TestBadRefInHistory(t *testing.T) {
	base := fieldsBase("Title")
	good, bad := titled("good"), titled("bad")
	ref := gkp.BinaryReference{Name: "file"}
	ref.Value.ID = missingRef
	bad.Binaries = []gkp.BinaryReference{ref}
	firstEntry(base).Histories = []gkp.History{{Entries: []gkp.Entry{good, bad}}}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Entries = nil
	remote.Content.Root.Groups[0].Entries = nil
	if _, err := merge.Merge(base, local, remote, merge.Options{}); !errors.Is(err, merge.ErrStructure) {
		t.Fatalf("err %v, want ErrStructure", err)
	}
}

// TestMetaRules checks the rules and the choice for the database settings.
func TestMetaRules(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	local, remote := copyDB(t, base), copyDB(t, base)
	remote.Content.Meta.DatabaseName = "remote"
	if res := mustMerge(t, base, local, remote); res.Database.Content.Meta.DatabaseName != "remote" {
		t.Fatal("a remote change of the settings is not applied")
	}
	local.Content.Meta.DatabaseName = "remote"
	if res := mustMerge(t, base, local, remote); len(res.Plan.Conflicts) != 0 {
		t.Fatal("the same change of the settings is a conflict")
	}
	local.Content.Meta.DatabaseName = "local"
	opts := merge.Options{Resolutions: map[string]merge.Choice{merge.MetaKey: merge.ChoiceRemote}}
	res, err := merge.Merge(base, local, remote, opts)
	if err != nil || res.Database.Content.Meta.DatabaseName != "remote" || res.Plan.Unresolved() != 0 {
		t.Fatalf("choice remote for the settings: err %v", err)
	}
	opts.Resolutions[merge.MetaKey] = "both"
	if _, err := merge.Merge(base, local, remote, opts); !errors.Is(err, merge.ErrResolve) {
		t.Fatalf("bad choice for the settings: err %v, want ErrResolve", err)
	}
}

// TestKeptObjectLosesTombstone checks the tombstones of kept objects.
func TestKeptObjectLosesTombstone(t *testing.T) {
	base := fieldsBase("Title")
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	local, remote := copyDB(t, base), copyDB(t, base)
	entryID, groupID := firstEntry(base).UUID, gkp.UUID{uuidGolf}
	localRoot := &local.Content.Root.Groups[0]
	localRoot.Entries, localRoot.Groups = nil, nil
	for _, id := range []gkp.UUID{entryID, groupID, entryID} {
		local.Content.Root.DeletedObjects = append(local.Content.Root.DeletedObjects, gkp.DeletedObjectData{UUID: id})
	}
	firstEntry(remote).Values[0].Value.Content = "edited"
	remote.Content.Root.Groups[0].Groups[0].Entries = []gkp.Entry{titled("new")}
	res := mustMerge(t, base, local, remote)
	if deleted := res.Database.Content.Root.DeletedObjects; len(deleted) != 0 {
		t.Fatalf("got %d tombstones, want none for kept objects", len(deleted))
	}
}

// TestUnresolvedCount checks the count of conflicts without a choice.
func TestUnresolvedCount(t *testing.T) {
	plan := merge.Plan{Conflicts: []merge.Conflict{{Resolution: merge.Unresolved}, {Resolution: "local"}}}
	if plan.Unresolved() != 1 {
		t.Fatalf("unresolved %d, want 1", plan.Unresolved())
	}
}

// TestTombstoneDedup checks that one tombstone on two sides stays one.
func TestTombstoneDedup(t *testing.T) {
	base := fieldsBase("Title")
	gone := gkp.DeletedObjectData{UUID: gkp.UUID{uuidGolf}}
	base.Content.Root.DeletedObjects = []gkp.DeletedObjectData{gone}
	local, remote := copyDB(t, base), copyDB(t, base)
	if deleted := mustMerge(t, base, local, remote).Database.Content.Root.DeletedObjects; len(deleted) != 1 {
		t.Fatalf("got %d tombstones, want 1", len(deleted))
	}
}

// TestProtectedFileStaysProtected checks the memory protection flag of a
// file from a side with the same format.
func TestProtectedFileStaysProtected(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	binary := remote.AddBinary([]byte("secret"))
	binary.MemoryProtection = 1
	firstEntry(remote).Binaries = []gkp.BinaryReference{binary.CreateReference("file")}
	res := mustMerge(t, base, local, remote)
	merged := firstEntry(res.Database)
	if got := res.Database.FindBinary(merged.Binaries[0].Value.ID); got == nil || got.MemoryProtection != 1 {
		t.Fatal("the protected file lost its memory protection flag")
	}
}

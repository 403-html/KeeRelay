// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"errors"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// These tests pin merge rules that the mutation run found untested.
const (
	uuidPapa    = 0x50
	uuidQuebec  = 0x60
	shortUUID   = "abcd"
	summaryMods = 1
	missingRef  = 99
)

func mustMerge(t *testing.T, base, local, remote *gkp.Database) *merge.Result {
	t.Helper()
	res, err := merge.Merge(base, local, remote, merge.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func hasConflict(plan merge.Plan, kind merge.ConflictKind) bool {
	for _, conflict := range plan.Conflicts {
		if conflict.Kind == kind {
			return true
		}
	}
	return false
}

// TestKeepDeletedParentOfGroup checks a deleted group with a new subgroup.
func TestKeepDeletedParentOfGroup(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("P", uuidPapa)}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	remote.Content.Root.Groups[0].Groups[0].Groups = []gkp.Group{newGroup("Q", uuidQuebec)}
	res := mustMerge(t, base, local, remote)
	papa := findGroup(&res.Database.Content.Root.Groups[0], "P")
	if papa == nil || len(papa.Groups) != 1 {
		t.Fatal("deleted group P with a new subgroup is not kept")
	}
	if !hasConflict(res.Plan, merge.DeleteNonEmpty) {
		t.Fatal("no delete_nonempty conflict for group P")
	}
}

// TestKeepDeletedAncestors checks that all deleted ancestors are kept.
func TestKeepDeletedAncestors(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	papa := newGroup("P", uuidPapa)
	papa.Groups = []gkp.Group{newGroup("Q", uuidQuebec)}
	base.Content.Root.Groups[0].Groups = []gkp.Group{papa}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	remote.Content.Root.Groups[0].Groups[0].Groups[0].Entries = []gkp.Entry{titled("new")}
	res := mustMerge(t, base, local, remote)
	root := &res.Database.Content.Root.Groups[0]
	quebec := findGroup(root, "Q")
	if findGroup(root, "P") == nil || quebec == nil || len(quebec.Entries) != 1 {
		t.Fatal("the deleted ancestors of a new entry are not kept")
	}
}

// TestTombstoneOnlyForDeleted checks that only deleted objects get tombstones.
func TestTombstoneOnlyForDeleted(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	gone, kept := titled("gone"), titled("kept")
	base.Content.Root.Groups[0].Entries = []gkp.Entry{gone, kept}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Entries = local.Content.Root.Groups[0].Entries[1:]
	res := mustMerge(t, base, local, remote)
	deleted := res.Database.Content.Root.DeletedObjects
	if len(deleted) != 1 || deleted[0].UUID != gone.UUID {
		t.Fatalf("got %d tombstones, want one for the deleted entry", len(deleted))
	}
	if changes := res.Plan.Changes; len(changes) != 1 || changes[0].Group != "" {
		t.Fatalf("changes %+v, want one delete without a group", changes)
	}
}

// TestDeleteSubtree checks that a deleted subtree stays deleted.
func TestDeleteSubtree(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	papa := newGroup("P", uuidPapa)
	papa.Groups = []gkp.Group{newGroup("Q", uuidQuebec)}
	base.Content.Root.Groups[0].Groups = []gkp.Group{papa}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	res := mustMerge(t, base, local, remote)
	if len(res.Database.Content.Root.Groups[0].Groups) != 0 || len(res.Plan.Conflicts) != 0 {
		t.Fatal("a deleted subtree came back or made a conflict")
	}
}

func fieldsBase(keys ...string) *gkp.Database {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	entry := gkp.NewEntry()
	for _, key := range keys {
		entry.Values = append(entry.Values, gkp.ValueData{Key: key, Value: gkp.V{Content: key}})
	}
	base.Content.Root.Groups[0].Entries = []gkp.Entry{entry}
	return base
}

// TestPatchRemovesFirstField checks a remote delete of the first field.
func TestPatchRemovesFirstField(t *testing.T) {
	base := fieldsBase("Notes", "Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[1].Value.Content = "edited"
	firstEntry(remote).Values = firstEntry(remote).Values[1:]
	merged := firstEntry(mustMerge(t, base, local, remote).Database)
	if len(merged.Values) != 1 || merged.GetTitle() != "edited" {
		t.Fatalf("merged fields %+v, want only the edited title", merged.Values)
	}
}

// TestPatchReplacesFirstField checks a remote edit of the first field.
func TestPatchReplacesFirstField(t *testing.T) {
	base := fieldsBase("Notes", "Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[1].Value.Content = "edited"
	firstEntry(remote).Values[0].Value.Content = "remote"
	merged := firstEntry(mustMerge(t, base, local, remote).Database)
	if len(merged.Values) != 2 || merged.GetContent("Notes") != "remote" {
		t.Fatalf("merged fields %+v, want the remote notes", merged.Values)
	}
}

// TestPatchAddsField checks a remote new field beside a local edit.
func TestPatchAddsField(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[0].Value.Content = "edited"
	added := gkp.ValueData{Key: "Notes", Value: gkp.V{Content: "remote"}}
	firstEntry(remote).Values = append(firstEntry(remote).Values, added)
	merged := firstEntry(mustMerge(t, base, local, remote).Database)
	if len(merged.Values) != 2 || merged.GetContent("Notes") != "remote" {
		t.Fatalf("merged fields %+v, want the remote notes", merged.Values)
	}
}

// TestMetaCustomData checks that a one-sided change of meta custom data wins.
func TestMetaCustomData(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Meta.CustomData = []gkp.CustomData{
		{Key: "plugin", Value: "old"}, {Key: "mine", Value: "old"}, {Key: "drop", Value: "x"},
	}
	local, remote := copyDB(t, base), copyDB(t, base)
	remote.Content.Meta.CustomData[0].Value = "new"
	local.Content.Meta.CustomData[1].Value = "local"
	local.Content.Meta.CustomData = local.Content.Meta.CustomData[:2]
	custom := mustMerge(t, base, local, remote).Database.Content.Meta.CustomData
	if len(custom) != 2 || custom[0].Value != "new" || custom[1].Value != "local" {
		t.Fatalf("meta custom data %+v, want plugin=new and mine=local", custom)
	}
}

// TestRejectsBadInput checks unrelated roots and a bad resolution key.
func TestRejectsBadInput(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	other := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	if _, err := merge.Merge(base, copyDB(t, base), other, merge.Options{}); !errors.Is(err, merge.ErrUnrelated) {
		t.Fatalf("remote root differs: err %v, want ErrUnrelated", err)
	}
	if _, err := merge.Merge(base, other, copyDB(t, base), merge.Options{}); !errors.Is(err, merge.ErrUnrelated) {
		t.Fatalf("local root differs: err %v, want ErrUnrelated", err)
	}
	opts := merge.Options{Resolutions: map[string]merge.Choice{shortUUID: merge.ChoiceLocal}}
	if _, err := merge.Merge(base, copyDB(t, base), copyDB(t, base), opts); !errors.Is(err, merge.ErrResolve) {
		t.Fatalf("short uuid: err %v, want ErrResolve", err)
	}
}

// TestReportSummary checks the counts and the default labels of a report.
func TestReportSummary(t *testing.T) {
	plan := merge.Plan{Changes: []merge.Change{
		{Operation: merge.OpAdd}, {Operation: merge.OpModify},
		{Operation: merge.OpDelete}, {Operation: merge.OpMove},
	}}
	report := merge.NewReport(plan, merge.Labels{})
	summary := report.Summary
	counts := []int{summary.Added, summary.Modified, summary.Deleted, summary.Moved}
	for _, count := range counts {
		if count != summaryMods {
			t.Fatalf("summary %+v, want one of each", summary)
		}
	}
	if report.Sides.Base != string(merge.Base) || report.Sides.Remote != string(merge.Remote) {
		t.Fatalf("labels %+v, want the defaults", report.Sides)
	}
}

// TestRejectsBadStructure checks databases that the merge cannot read.
func TestRejectsBadStructure(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	noRoot := copyDB(t, base)
	noRoot.Content.Root = nil
	duplicate := copyDB(t, base)
	twin := newGroup("twin", uuidPapa)
	duplicate.Content.Root.Groups[0].Groups = []gkp.Group{twin, twin}
	badRef := copyDB(t, base)
	ref := gkp.BinaryReference{Name: "file"}
	ref.Value.ID = missingRef
	firstEntry(badRef).Binaries = []gkp.BinaryReference{ref}
	for name, remote := range map[string]*gkp.Database{
		"no content": {}, "no root": noRoot, "duplicate group": duplicate, "missing binary": badRef,
	} {
		if _, err := merge.Merge(base, copyDB(t, base), remote, merge.Options{}); !errors.Is(err, merge.ErrStructure) {
			t.Errorf("%s: err %v, want ErrStructure", name, err)
		}
	}
	if _, err := merge.Merge(base, copyDB(t, base), nil, merge.Options{}); !errors.Is(err, merge.ErrStructure) {
		t.Errorf("nil database: err %v, want ErrStructure", err)
	}
}

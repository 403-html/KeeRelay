// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"errors"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"

	"github.com/403-html/keerelay/core/merge"
)

// comparison returns the comparison of the only conflict of a merge.
func comparison(t *testing.T, base, local, remote *gkp.Database) merge.Comparison {
	t.Helper()
	conflicts := mustMerge(t, base, local, remote).Plan.Conflicts
	items, err := merge.Compare(base, local, remote, conflicts)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Conflict != conflicts[0] {
		t.Fatalf("comparisons %+v, want one", items)
	}
	return items[0]
}

func wantFields(t *testing.T, got []merge.FieldPair, want ...merge.FieldPair) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("fields %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("field %+v, want %+v", got[i], want[i])
		}
	}
}

func plain(text string) merge.Value  { return merge.Value{Exists: true, Text: text} }
func hidden(text string) merge.Value { return merge.Value{Exists: true, Secret: true, Text: text} }

// TestCompareEntries checks that only fields in conflict are shown, and
// that all fields that can hold a secret have the mark.
func TestCompareEntries(t *testing.T) {
	base := fieldsBase("Title")
	entry := firstEntry(base)
	entry.Values = []gkp.ValueData{
		{Key: "Title", Value: gkp.V{Content: "old"}},
		{Key: "URL", Value: gkp.V{Content: "old", Protected: wrappers.NewBoolWrapper(true)}},
		{Key: "Notes", Value: gkp.V{Content: "old"}},
		{Key: "UserName", Value: gkp.V{Content: "old"}},
		{Key: "Password", Value: gkp.V{Content: "old"}},
	}
	entry.CustomData = []gkp.CustomData{{Key: "plugin", Value: "old"}}
	local, remote := copyDB(t, base), copyDB(t, base)
	edited := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	firstEntry(local).Times.LastModificationTime.Time = edited
	firstEntry(remote).Times.LastModificationTime = nil
	for side, db := range map[string]*gkp.Database{"a:local": local, "a:remote": remote} {
		for i := range 3 {
			firstEntry(db).Values[i].Value.Content = side
		}
		firstEntry(db).CustomData[0].Value = side
	}
	firstEntry(local).Values[3].Value.Content = "only local"
	firstEntry(remote).Values[4].Value.Content = "only remote"
	got := comparison(t, base, local, remote)
	wantFields(t, got.Fields,
		merge.FieldPair{Name: "custom data plugin", Local: hidden("a:local"), Remote: hidden("a:remote")},
		merge.FieldPair{Name: "Notes", Local: hidden("a:local"), Remote: hidden("a:remote")},
		merge.FieldPair{Name: "Title", Local: plain("a:local"), Remote: plain("a:remote")},
		merge.FieldPair{Name: "URL", Local: hidden("a:local"), Remote: hidden("a:remote")})
	root := base.Content.Root.Groups[0].Name
	if want := (merge.Version{Exists: true, Name: "a:local", Group: root, Modified: edited}); got.Local != want {
		t.Errorf("local %+v, want %+v", got.Local, want)
	}
	if want := (merge.Version{Exists: true, Name: "a:remote", Group: root}); got.Remote != want {
		t.Errorf("remote %+v, want %+v", got.Remote, want)
	}
}

// TestCompareDeleted shows only the fields that the other side changed.
func TestCompareDeleted(t *testing.T) {
	base, local, remote := deleteModifySides(t)
	got := comparison(t, base, local, remote)
	if got.Local.Exists || got.Remote.Name != "edited" {
		t.Fatalf("versions %+v and %+v", got.Local, got.Remote)
	}
	if want := base.Content.Root.Groups[0].Name + "/G"; got.Remote.Group != want {
		t.Fatalf("group %q, want %q", got.Remote.Group, want)
	}
	wantFields(t, got.Fields, merge.FieldPair{Name: "Title", Remote: plain("edited")})
	got = comparison(t, base, remote, local)
	wantFields(t, got.Fields, merge.FieldPair{Name: "Title", Local: plain("edited")})
}

func TestCompareAdded(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	added := titled("one")
	added.Values = append(added.Values, gkp.ValueData{Key: "PIN", Value: gkp.V{Content: "12"}})
	twin := titled("two")
	twin.UUID, twin.Times = added.UUID, added.Times
	local.Content.Root.Groups[0].Entries = append(local.Content.Root.Groups[0].Entries, added)
	remote.Content.Root.Groups[0].Entries = append(remote.Content.Root.Groups[0].Entries, twin)
	got := comparison(t, base, local, remote)
	wantFields(t, got.Fields,
		merge.FieldPair{Name: "PIN", Local: hidden("12")},
		merge.FieldPair{Name: "Title", Local: plain("one"), Remote: plain("two")})
}

func TestCompareAttachments(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	for text, db := range map[string]*gkp.Database{"one": local, "two": remote} {
		binary := db.AddBinary([]byte(text))
		firstEntry(db).Binaries = []gkp.BinaryReference{binary.CreateReference("key")}
	}
	got := comparison(t, base, local, remote)
	if len(got.Fields) != 1 || got.Fields[0].Name != "attachment key" || !got.Fields[0].Local.Secret {
		t.Fatalf("fields %+v", got.Fields)
	}
}

func TestCompareGroups(t *testing.T) {
	base := fieldsBase("Title")
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	local, remote := copyDB(t, base), copyDB(t, base)
	for text, db := range map[string]*gkp.Database{"one": local, "two": remote} {
		group := &db.Content.Root.Groups[0].Groups[0]
		group.Name, group.Notes = text, text
	}
	got := comparison(t, base, local, remote)
	if got.Local.Name != "one" || got.Remote.Group != base.Content.Root.Groups[0].Name {
		t.Fatalf("versions %+v and %+v", got.Local, got.Remote)
	}
	wantFields(t, got.Fields,
		merge.FieldPair{Name: "name", Local: plain("one"), Remote: plain("two")},
		merge.FieldPair{Name: "notes", Local: hidden("one"), Remote: hidden("two")})
}

func TestCompareMeta(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	edited := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	local.Content.Meta.DatabaseName, remote.Content.Meta.DatabaseName = "one", "two"
	local.Content.Meta.SettingsChanged = &wrappers.TimeWrapper{Time: edited}
	remote.Content.Meta.SettingsChanged = nil
	got := comparison(t, base, local, remote)
	if want := (merge.Version{Exists: true, Name: "one", Modified: edited}); got.Local != want {
		t.Errorf("local %+v, want %+v", got.Local, want)
	}
	if want := (merge.Version{Exists: true, Name: "two"}); got.Remote != want {
		t.Errorf("remote %+v, want %+v", got.Remote, want)
	}
}

// TestCompareRoot compares the root group, which has no parent.
func TestCompareRoot(t *testing.T) {
	base := fieldsBase("Title")
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Name, remote.Content.Root.Groups[0].Name = "one", "two"
	if got := comparison(t, base, local, remote); got.Local.Group != "" || got.Local.Name != "one" {
		t.Fatalf("local %+v", got.Local)
	}
}

func TestCompareErrors(t *testing.T) {
	base := fieldsBase("Title")
	for _, id := range []string{"xx", "aa"} {
		_, err := merge.Compare(base, base, base, []merge.Conflict{{Object: merge.ObjEntry, UUID: id}})
		if !errors.Is(err, merge.ErrResolve) {
			t.Errorf("uuid %q: error %v", id, err)
		}
	}
	if _, err := merge.Compare(base, nil, base, nil); !errors.Is(err, merge.ErrStructure) {
		t.Errorf("error %v for a missing database", err)
	}
}

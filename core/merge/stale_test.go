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

// staleBase has the entry "wiki" in the root and the group "work" with
// the entry "jira".
func staleBase() *gkp.Database {
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	root := &db.Content.Root.Groups[0]
	wiki := gkp.NewEntry()
	wiki.Values = []gkp.ValueData{{Key: "Title", Value: gkp.V{Content: "wiki"}}}
	jira := gkp.NewEntry()
	jira.Values = []gkp.ValueData{{Key: "Title", Value: gkp.V{Content: "jira"}}}
	work := gkp.NewGroup()
	work.Name = "work"
	work.Entries = []gkp.Entry{jira}
	root.Entries = []gkp.Entry{wiki}
	root.Groups = []gkp.Group{work}
	return db
}

// later is a fixed time, so that two copies of one edit are equal.
func later() *wrappers.TimeWrapper {
	return &wrappers.TimeWrapper{Time: time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)}
}

// change is an edit of a database, like an app does it.
type change func(db *gkp.Database)

func editWiki(value string) change {
	return func(db *gkp.Database) {
		entry := firstEntry(db)
		entry.Values[0].Value.Content = value
		entry.Times.LastModificationTime = later()
	}
}

func addShop(db *gkp.Database) {
	shop := gkp.NewEntry()
	shop.UUID = gkp.UUID{1}
	db.Content.Root.Groups[0].Entries = append(db.Content.Root.Groups[0].Entries, shop)
}

// deleteShop deletes the entry of addShop and records the deletion.
func deleteShop(db *gkp.Database) {
	root := &db.Content.Root.Groups[0]
	root.Entries = root.Entries[:1]
	db.Content.Root.DeletedObjects = append(db.Content.Root.DeletedObjects, gkp.DeletedObjectData{UUID: gkp.UUID{1}})
}

func deleteWiki(db *gkp.Database) {
	root := &db.Content.Root.Groups[0]
	id := root.Entries[0].UUID
	root.Entries = nil
	db.Content.Root.DeletedObjects = append(db.Content.Root.DeletedObjects, gkp.DeletedObjectData{UUID: id})
}

func deleteWork(db *gkp.Database) {
	root := &db.Content.Root.Groups[0]
	id := root.Groups[0].UUID
	root.Groups = nil
	db.Content.Root.DeletedObjects = append(db.Content.Root.DeletedObjects, gkp.DeletedObjectData{UUID: id})
}

func renameWork(db *gkp.Database) {
	work := &db.Content.Root.Groups[0].Groups[0]
	work.Name = "office"
	work.Times.LastModificationTime = later()
}

func touchWork(db *gkp.Database) {
	db.Content.Root.Groups[0].Groups[0].Times.LastModificationTime = later()
}

// moveWiki moves the entry "wiki" into the group "work".
func moveWiki(db *gkp.Database) {
	root := &db.Content.Root.Groups[0]
	root.Groups[0].Entries = append(root.Groups[0].Entries, root.Entries[0])
	root.Entries = nil
}

// moveWork moves the group "work" into a new group "archive".
func moveWork(db *gkp.Database) {
	root := &db.Content.Root.Groups[0]
	archive := gkp.NewGroup()
	archive.UUID = gkp.UUID{2}
	archive.Times.LastModificationTime = later()
	archive.Groups = root.Groups
	root.Groups = []gkp.Group{archive}
}

func apply(t *testing.T, base *gkp.Database, changes ...change) *gkp.Database {
	t.Helper()
	db := copyDB(t, base)
	for _, edit := range changes {
		edit(db)
	}
	return db
}

func TestStale(t *testing.T) {
	for _, item := range []struct {
		name    string
		written []change
		local   []change
		want    bool
	}{
		{"edit, old copy", []change{editWiki("new")}, nil, true},
		{"edit, reloaded", []change{editWiki("new")}, []change{editWiki("new")}, false},
		{"edit, edited again", []change{editWiki("new")}, []change{editWiki("newer")}, false},
		{"addition, old copy", []change{addShop}, []change{renameWork}, true},
		{"addition, deleted", []change{addShop}, []change{deleteShop}, false},
		{"deletion, old copy", []change{deleteWiki}, nil, true},
		{"deletion, reloaded", []change{deleteWiki}, []change{deleteWiki}, false},
		{"group deletion, old copy", []change{deleteWork}, nil, true},
		{"group deletion, reloaded", []change{deleteWork}, []change{deleteWork}, false},
		{"group rename, old copy", []change{renameWork}, nil, true},
		{"group time, old copy", []change{touchWork}, nil, true},
		{"entry move, old copy", []change{moveWiki}, nil, true},
		{"group move, old copy", []change{moveWork}, nil, true},
		{"group move, reloaded", []change{moveWork}, []change{moveWork}, false},
		{"no change", nil, []change{editWiki("new")}, false},
	} {
		t.Run(item.name, func(t *testing.T) {
			before := staleBase()
			written := apply(t, before, item.written...)
			local := apply(t, before, item.local...)
			got, err := merge.Stale(before, written, local)
			if err != nil || got != item.want {
				t.Fatalf("stale %v, %v, want %v", got, err, item.want)
			}
		})
	}
}

func TestStaleRejectsBadInput(t *testing.T) {
	for i := range 3 {
		dbs := []*gkp.Database{staleBase(), staleBase(), staleBase()}
		dbs[i] = nil
		if _, err := merge.Stale(dbs[0], dbs[1], dbs[2]); !errors.Is(err, merge.ErrStructure) {
			t.Errorf("database %d: error %v", i, err)
		}
	}
}

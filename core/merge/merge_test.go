// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"encoding/json"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// copyDB returns a database with a deep copy of the content of source.
func copyDB(t *testing.T, source *gkp.Database) *gkp.Database {
	t.Helper()
	data, err := json.Marshal(source.Content)
	if err != nil {
		t.Fatal(err)
	}
	copied := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	copied.Content = &gkp.DBContent{}
	if err := json.Unmarshal(data, copied.Content); err != nil {
		t.Fatal(err)
	}
	return copied
}

func firstEntry(db *gkp.Database) *gkp.Entry {
	return &db.Content.Root.Groups[0].Entries[0]
}

// TestMergeInMemory runs the domain without files or adapters.
func TestMergeInMemory(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	sample := gkp.NewEntry()
	sample.Values = []gkp.ValueData{
		{Key: "Title", Value: gkp.V{Content: "Wiki"}},
		{Key: "Password", Value: gkp.V{Content: "old-pass"}},
	}
	base.Content.Root.Groups[0].Entries = []gkp.Entry{sample}
	local, remote := copyDB(t, base), copyDB(t, base)
	entry := firstEntry(local)
	entry.Values[entry.GetIndex("Password")].Value.Content = "new-pass"
	entry.Times.LastModificationTime.Time = time.Now().Add(time.Hour)
	res, err := merge.Merge(base, local, remote, merge.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := firstEntry(res.Database).GetPassword(); got != "new-pass" {
		t.Fatal("the merged entry does not have the local change")
	}
	changes := res.Plan.Changes
	if len(changes) != 1 || changes[0].Operation != merge.OpModify || changes[0].Source != merge.Local {
		t.Fatalf("plan %+v, want one modify from local", changes)
	}
	if res.Plan.Unresolved() != 0 {
		t.Fatal("the plan has unresolved conflicts")
	}
}

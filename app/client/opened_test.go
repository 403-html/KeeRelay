// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/vault"
)

// countOpens counts how often the sync decrypts each file.
type countOpens struct {
	client.Databases
	opens map[string]int
}

func (count countOpens) Open(label string, data []byte) (*gkp.Database, error) {
	count.opens[vault.Sum(data)]++
	return count.Databases.Open(label, data)
}

// TestSyncOpensEachFileOnce merges, and then saves after the merge. Both
// syncs compare the local database with more than one other version.
func TestSyncOpensEachFileOnce(t *testing.T) {
	home, travel := pair(t)
	home.unlocked = true
	databases := home.service.Databases
	background := func(files int) {
		t.Helper()
		count := countOpens{databases, map[string]int{}}
		home.service.Databases = count
		if _, err := home.service.Sync(context.Background(), client.Options{Background: true}); err != nil {
			t.Fatal(err)
		}
		if len(count.opens) != files {
			t.Errorf("the sync opened %d files, want %d", len(count.opens), files)
		}
		for sum, opens := range count.opens {
			if opens != 1 {
				t.Errorf("the sync opened the file %s %d times", sum, opens)
			}
		}
	}
	travel.edit(add("travel"))
	travel.sync()
	home.edit(add("home"))
	background(4)
	home.edit(add("later"))
	background(3)
}

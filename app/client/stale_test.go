// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"os"
	"path/filepath"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// staleSave changes an old copy and saves it, like an app that did not
// reload the file after a download.
func (dev *device) staleSave(old *gkp.Database, change func(root *gkp.Group)) {
	dev.t.Helper()
	change(&old.Content.Root.Groups[0])
	must(dev.t, kdbxfile.Save(old, dev.path))
}

// staleSetup gives home a download from travel and an app with the
// database from before the download.
func staleSetup(t *testing.T) (home, travel *device, old *gkp.Database) {
	t.Helper()
	home, travel = pair(t)
	old = home.open()
	travel.edit(add("shop"))
	travel.edit(set("mail", "Password", "travel-mail"))
	travel.sync()
	must(t, home.background())
	return home, travel, old
}

// wantFields fails if a field of the device does not have the value.
func wantFields(t *testing.T, dev *device, fields [][3]string) {
	t.Helper()
	for _, field := range fields {
		if got := dev.field(field[0], field[1]); got != field[2] {
			t.Errorf("%s %s is %q, want %q", field[0], field[1], got, field[2])
		}
	}
}

// TestStaleAppKeepsTheDownload saves old data over a download. With the
// password, the daemon must merge it and keep both changes.
func TestStaleAppKeepsTheDownload(t *testing.T) {
	home, travel, old := staleSetup(t)
	home.unlocked = true
	home.staleSave(old, add("bank"))
	must(t, home.background())
	travel.sync()
	want := [][3]string{
		{"shop", "Title", "shop"},
		{"mail", "Password", "travel-mail"},
		{"bank", "Title", "bank"},
	}
	wantFields(t, home, want)
	wantFields(t, travel, want)
}

// TestStaleAppWithoutThePassword saves old data over a download. Without
// the password, the daemon cannot merge, so it must not upload. A sync of
// the user then merges.
func TestStaleAppWithoutThePassword(t *testing.T) {
	home, travel, old := staleSetup(t)
	home.staleSave(old, add("bank"))
	saved := home.bytes()
	uploads := home.remote.calls["upload"]
	home.locked = true
	wantErr(t, home.background(), replica.ErrLocked)
	if home.remote.calls["upload"] != uploads {
		t.Error("the daemon uploaded old data over the download")
	}
	if string(home.bytes()) != string(saved) {
		t.Error("the daemon replaced the edit of the user")
	}
	home.locked = false
	home.sync()
	travel.sync()
	wantFields(t, travel, [][3]string{
		{"shop", "Title", "shop"},
		{"mail", "Password", "travel-mail"},
		{"bank", "Title", "bank"},
	})
}

// TestEditAfterADownload edits the entry that the download changed. The
// app reloaded the file, so this is a normal upload and not a conflict.
func TestEditAfterADownload(t *testing.T) {
	home, travel, _ := staleSetup(t)
	home.unlocked = true
	home.edit(set("mail", "Password", "home-mail"))
	result, err := home.service.Sync(t.Context(), client.Options{Background: true})
	must(t, err)
	wantOps(t, result, replica.Upload)
	travel.sync()
	wantFields(t, travel, [][3]string{{"mail", "Password", "home-mail"}})
}

// TestStaleAppAndANewRevision saves old data over a download while the
// server has a newer revision. The merge keeps all three changes.
func TestStaleAppAndANewRevision(t *testing.T) {
	home, travel, old := staleSetup(t)
	home.staleSave(old, add("bank"))
	travel.edit(add("club"))
	travel.sync()
	wantOps(t, home.sync(), replica.Merge, replica.Upload)
	travel.sync()
	wantFields(t, travel, [][3]string{
		{"shop", "Title", "shop"},
		{"mail", "Password", "travel-mail"},
		{"bank", "Title", "bank"},
		{"club", "Title", "club"},
	})
}

// TestAdoptAfterADownload puts the latest revision at the path. This needs
// no check and no password.
func TestAdoptAfterADownload(t *testing.T) {
	home, travel, _ := staleSetup(t)
	travel.edit(add("club"))
	travel.sync()
	home.locked = true
	home.write(travel.bytes())
	result, err := home.service.Sync(t.Context(), client.Options{Background: true})
	must(t, err)
	wantOps(t, result)
	if home.state().Base.SHA256 != vault.Sum(travel.bytes()) {
		t.Error("the device did not adopt the latest revision")
	}
}

// TestStaleCheckWithoutSnapshots loses the snapshots. Then the check
// cannot compare, and the sync continues as before.
func TestStaleCheckWithoutSnapshots(t *testing.T) {
	for _, name := range []string{"old", "new"} {
		t.Run(name, func(t *testing.T) {
			home, travel, _ := staleSetup(t)
			written := home.state().Written
			sha := map[string]string{"old": written.Old, "new": written.New}[name]
			must(t, os.Remove(filepath.Join(home.store.Dir, "snapshots", sha+".kdbx")))
			home.edit(add("bank"))
			wantOps(t, home.sync(), replica.Upload)
			if home.state().Written != nil {
				t.Error("the record of the replacement stays")
			}
			travel.sync()
			wantFields(t, travel, [][3]string{{"bank", "Title", "bank"}})
		})
	}
}

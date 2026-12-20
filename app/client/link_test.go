// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

func TestFirstUpload(t *testing.T) {
	server := newServer(t)
	home, travel := newDevice(t, server, "home"), newDevice(t, server, "travel")
	_, err := home.service.Setup(context.Background(), client.Options{})
	if err == nil {
		t.Fatal("a setup without a file and without a revision did not fail")
	}
	home.write([]byte("junk"))
	home.setupErr(replica.ErrCorrupt)
	home.create()
	home.remote.before["revisions"] = func() error { return errBroken }
	home.setupErr(errBroken)
	_, err = home.store.Load()
	wantErr(t, err, replica.ErrNotLinked)
	delete(home.remote.before, "revisions")
	result := home.setup()
	wantOps(t, result, replica.Upload)
	state := home.state()
	if result.Base.Revision != 1 || state.Database != home.path || state.Server != "https://one" || state.Base != result.Base {
		t.Fatalf("result %+v, state %+v", result, state)
	}
	wantOps(t, home.setup())
	travel.create()
	travel.setupErr(replica.ErrNoAncestor)
}

// TestFirstUploadAgain stops the first upload. The next sync completes it.
func TestFirstUploadAgain(t *testing.T) {
	home := newDevice(t, newServer(t), "home")
	home.create()
	home.remote.before["upload"] = func() error { return errBroken }
	home.setupErr(errBroken)
	delete(home.remote.before, "upload")
	wantOps(t, home.sync(), replica.Upload)
}

// TestLinkACopy links a copy of an old revision. The setup then brings
// it to the latest revision.
func TestLinkACopy(t *testing.T) {
	home, travel := pair(t)
	must(t, travel.store.Delete())
	home.edit(add("shop"))
	home.sync()
	wantOps(t, travel.setup(), replica.Download)
	if travel.field("shop", "Title") == "" || travel.state().Base.Revision != 2 {
		t.Fatal("the setup did not download the latest revision")
	}
}

func TestDownload(t *testing.T) {
	home, travel := pair(t)
	must(t, os.Remove(travel.path))
	travel.syncErr(replica.ErrMissing)
	wantOps(t, travel.setup(), replica.Restore)
	if vault.Sum(travel.bytes()) != vault.Sum(home.bytes()) {
		t.Fatal("the setup did not restore the missing file")
	}
	must(t, os.Remove(travel.path))
	must(t, travel.store.Delete())
	travel.remote.corrupt = true
	travel.setupErr(vault.ErrDigest)
	travel.remote.corrupt = false
	travel.remote.before["latest"] = func() error { return errBroken }
	travel.setupErr(errBroken)
	delete(travel.remote.before, "latest")
	travel.remote.after["download"] = func() error { travel.create(); return nil }
	travel.setupErr(replica.ErrExists)
}

// TestNewPath checks that a config with a new path never mixes two
// databases.
func TestNewPath(t *testing.T) {
	home, _ := pair(t)
	old, moved := home.path, filepath.Join(home.dir, "moved.kdbx")
	home.path = moved
	home.restart()
	home.setupErr(replica.ErrOtherFile)
	home.create()
	home.syncErr(replica.ErrOtherFile)
	must(t, os.Remove(moved))
	must(t, os.Rename(old, moved))
	home.edit(add("shop"))
	wantOps(t, home.sync(), replica.Upload)
	if home.state().Database != moved {
		t.Fatal("the state has the old path")
	}
	// An equal copy at a new path is the same database.
	data := home.bytes()
	home.path = old
	home.restart()
	home.write(data)
	wantOps(t, home.sync())
	must(t, os.Remove(moved))
	must(t, os.Remove(old))
	home.path = moved
	home.restart()
	wantOps(t, home.setup(), replica.Restore)
}

// TestNewServer checks that a new address must have the same vault.
func TestNewServer(t *testing.T) {
	home, _ := pair(t)
	home.service.Server = "https://two"
	home.syncErr(replica.ErrServerChanged)
	home.remote.before["revisions"] = func() error { return errBroken }
	home.setupErr(errBroken)
	delete(home.remote.before, "revisions")
	wantOps(t, home.setup())
	wantOps(t, home.sync())
	other := newDevice(t, newServer(t), "other")
	other.create()
	other.setup()
	home.remote, home.service.Remote = other.remote, other.remote
	home.service.Server = "https://three"
	home.setupErr(replica.ErrOtherVault)
	home.syncErr(replica.ErrServerChanged)
}

// TestDamagedState checks that a damaged state never counts as no state.
func TestDamagedState(t *testing.T) {
	home, _ := pair(t)
	must(t, os.WriteFile(filepath.Join(home.store.Dir, "state.json"), []byte("{"), fileMode))
	_, setupErr := home.service.Setup(context.Background(), client.Options{})
	_, syncErr := home.service.Sync(context.Background(), client.Options{})
	for _, err := range []error{setupErr, syncErr} {
		if err == nil || errors.Is(err, replica.ErrNotLinked) {
			t.Fatalf("error %v for a damaged state", err)
		}
	}
}

// brokenStates fails the writes that a test selects.
type brokenStates struct {
	client.States
	saves, snapshots int
}

func (states *brokenStates) Save(state replica.State) error {
	states.saves--
	if states.saves == 0 {
		return errBroken
	}
	return states.States.Save(state)
}

func (states *brokenStates) SaveSnapshot(data []byte) error {
	states.snapshots--
	if states.snapshots == 0 {
		return errBroken
	}
	return states.States.SaveSnapshot(data)
}

// resolveRemote syncs and selects remote for each open conflict. It
// ignores errors, because the caller makes writes fail.
func (dev *device) resolveRemote() {
	dev.t.Helper()
	_, _ = dev.service.Sync(context.Background(), client.Options{})
	conflict := dev.state().Conflict
	if conflict == nil {
		return
	}
	choices := map[string]merge.Choice{}
	for _, key := range conflict.Open() {
		choices[key] = merge.ChoiceRemote
	}
	_, _ = dev.service.Conflicts()
	_, _ = dev.service.Resolve(choices)
	_, _ = dev.service.Sync(context.Background(), client.Options{})
}

func testFailedWrite(t *testing.T, states *brokenStates) {
	t.Helper()
	home, travel := diverge(t)
	travel.edit(add("shop"))
	travel.sync()
	states.States = home.store
	home.service.States = states
	home.resolveRemote()
	home.restart()
	home.resolveRemote()
	if result := home.sync(); result.Conflict != nil {
		t.Fatal("the conflict stays after the recovery")
	}
	if home.field("wiki", "Password") != "travel-pass" || home.field("shop", "Title") == "" ||
		!historyHas(home, "wiki", "home-pass") {
		t.Fatalf("a change is lost: %+v", states)
	}
}

// TestFailedWrites fails each write of the state one time. The next sync
// must always complete the merge without a lost change.
func TestFailedWrites(t *testing.T) {
	const writes = 8
	for number := 1; number <= writes; number++ {
		testFailedWrite(t, &brokenStates{saves: number})
		testFailedWrite(t, &brokenStates{snapshots: number})
	}
}

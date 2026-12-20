// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// publish makes a new revision without a device, like a hostile server.
func (dev *device) publish(data []byte) uint64 {
	dev.t.Helper()
	latest, err := dev.remote.server.Latest()
	must(dev.t, err)
	rev, err := dev.remote.server.Upload(vault.Upload{
		Device: dev.remote.device, Data: data, Digest: vault.FormatDigest(vault.Sum(data)),
		Preconditions: vault.Preconditions{IfMatch: latest.ETag()},
	})
	must(dev.t, err)
	return rev.Number
}

// accept syncs and accepts a revision with old data.
func (dev *device) accept(number uint64) (client.Result, error) {
	return dev.service.Sync(context.Background(), client.Options{AcceptRevision: number})
}

// TestOldData sends the first revision again as a new revision.
func TestOldData(t *testing.T) {
	home, travel := pair(t)
	old := home.bytes()
	home.edit(add("shop"))
	home.sync()
	travel.sync()
	number := home.publish(old)
	before := vault.Sum(home.bytes())
	home.syncErr(replica.ErrOldData)
	if _, err := home.accept(number - 1); err == nil || !strings.Contains(err.Error(), "-accept-revision 3") {
		t.Fatalf("error %v for another number", err)
	}
	if vault.Sum(home.bytes()) != before {
		t.Fatal("old data replaced the local file")
	}
	result, err := home.accept(number)
	must(t, err)
	wantOps(t, result, replica.Download)
	// A merge with old data also needs the user.
	travel.edit(add("bank"))
	travel.syncErr(replica.ErrOldData)
	result, err = travel.accept(number)
	must(t, err)
	wantOps(t, result, replica.Merge, replica.Upload)
	// A device can always upload its own old data.
	home.sync()
	home.write(old)
	wantOps(t, home.sync(), replica.Upload)
}

// TestInitRefusesARollback checks that init has the same checks as sync.
func TestInitRefusesARollback(t *testing.T) {
	home, _ := pair(t)
	old := home.bytes()
	home.edit(add("shop"))
	home.sync()
	base := home.state().Base
	must(t, os.Remove(home.path))
	other := newDevice(t, newServer(t), "other")
	other.write(old)
	other.setup()
	home.remote, home.service.Remote = other.remote, other.remote
	home.setupErr(replica.ErrRemoteReset)
	if home.state().Base != base || home.field("shop", "Title") == "" {
		t.Fatal("the init lost the newer database")
	}
}

// TestRestoreWithoutSnapshot gets the last revision from the server.
func TestRestoreWithoutSnapshot(t *testing.T) {
	home, _ := pair(t)
	snapshots := filepath.Join(home.store.Dir, "snapshots")
	must(t, os.Remove(home.path))
	must(t, os.RemoveAll(snapshots))
	home.remote.before["download"] = func() error { return errBroken }
	home.setupErr(errBroken)
	delete(home.remote.before, "download")
	wantOps(t, home.setup(), replica.Restore)
	must(t, os.Remove(home.path))
	home.remote.before["latest"] = func() error { home.create(); return errBroken }
	must(t, os.RemoveAll(snapshots))
	home.remote.after["download"] = func() error { home.create(); return nil }
	home.setupErr(replica.ErrExists)
}

// TestRestoreBeforeTheFirstRevision deletes the file after a first upload
// without a response.
func TestRestoreBeforeTheFirstRevision(t *testing.T) {
	home := newDevice(t, newServer(t), "home")
	home.create()
	home.remote.before["latest"] = func() error { return errBroken }
	home.setupErr(errBroken)
	// Nothing is synced yet, so the config can name another file.
	must(t, os.Rename(home.path, home.path+".new"))
	home.path += ".new"
	home.restart()
	delete(home.remote.before, "latest")
	home.remote.before["upload"] = func() error { return errBroken }
	home.setupErr(errBroken)
	must(t, os.Remove(home.path))
	delete(home.remote.before, "upload")
	wantOps(t, home.setup(), replica.Restore, replica.Upload)
}

// unrelated replaces the file with a database with another root group.
func (dev *device) unrelated() {
	dev.t.Helper()
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	db.Credentials = gkp.NewPasswordCredentials(dev.password)
	must(dev.t, kdbxfile.Save(db, dev.path))
}

// TestUnrelatedDatabase checks a new path if the old file is gone.
func TestUnrelatedDatabase(t *testing.T) {
	home, _ := pair(t)
	must(t, os.Remove(home.path))
	home.path = filepath.Join(home.dir, "unrelated.kdbx")
	home.restart()
	home.unrelated()
	home.setupErr(replica.ErrOtherFile)
	home.syncErr(replica.ErrOtherFile)
	home.password = newPassword
	home.restart()
	home.syncErr(replica.ErrCredentials)
	home.write([]byte("no database"))
	home.syncErr(replica.ErrCorrupt)
	must(t, os.RemoveAll(filepath.Join(home.store.Dir, "snapshots")))
	home.syncErr(replica.ErrBaseLost)
	if latest, _ := home.remote.server.Latest(); latest.Number != 1 {
		t.Fatal("the client uploaded an unrelated database")
	}
}

// TestMovedWithANewKey moves the file and changes its master key.
func TestMovedWithANewKey(t *testing.T) {
	home, _ := pair(t)
	db := home.open()
	must(t, os.Remove(home.path))
	home.path, home.password = filepath.Join(home.dir, "moved.kdbx"), newPassword
	db.Credentials = gkp.NewPasswordCredentials(newPassword)
	must(t, kdbxfile.Save(db, home.path))
	home.restart()
	home.syncErr(replica.ErrCredentials)
	home.askBoth()
	wantOps(t, home.sync(), replica.Upload)
	home.restart()
	wantOps(t, home.sync())
	if len(home.asked) != 0 {
		t.Fatal("the client checked the moved file again")
	}
}

// TestNewRegistration checks that a new device ID acknowledges again.
func TestNewRegistration(t *testing.T) {
	home, _ := pair(t)
	fresh, _, err := home.remote.server.Register("fresh")
	must(t, err)
	home.remote.device, home.service.DeviceID = fresh.DeviceID, fresh.DeviceID
	home.sync()
	for _, registered := range home.remote.server.Devices() {
		if registered.Base != 1 {
			t.Fatalf("device %s has base %d", registered.Name, registered.Base)
		}
	}
}

// TestOldDataAfterAnUpdate uses a state without a list of digests. An
// older client wrote such a state.
func TestOldDataAfterAnUpdate(t *testing.T) {
	home, travel := pair(t)
	old := home.bytes()
	state := home.state()
	state.Seen = nil
	must(t, home.store.Save(state))
	travel.edit(add("shop"))
	travel.sync()
	wantOps(t, home.sync(), replica.Download)
	home.publish(old)
	home.syncErr(replica.ErrOldData)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// digest returns what the user sees in the list of revisions.
func (dev *device) digest(number uint64) string {
	rev, _ := vault.Find(dev.remote.server.Revisions(), number)
	return rev.SHA256
}

func (dev *device) restore(number uint64) client.Result {
	dev.t.Helper()
	result, err := dev.service.Restore(context.Background(), number, dev.digest(number))
	must(dev.t, err)
	return result
}

func (dev *device) restoreErr(number uint64, want error) {
	dev.t.Helper()
	_, err := dev.service.Restore(context.Background(), number, dev.digest(number))
	wantErr(dev.t, err, want)
}

func (dev *device) want(revision uint64, secret string) {
	dev.t.Helper()
	if got := dev.state().Base.Revision; got != revision {
		dev.t.Fatalf("revision %d, want %d", got, revision)
	}
	if got := dev.field("wiki", "Password"); got != secret {
		dev.t.Fatalf("password %q, want %q", got, secret)
	}
}

func TestRestore(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	// This change is not on the server yet. It must stay in the history.
	home.edit(set("wiki", "Password", "third-pass"))
	result := home.restore(1)
	if !slices.Equal(result.Operations, []replica.Operation{replica.Download}) {
		t.Errorf("operations %v", result.Operations)
	}
	home.want(4, "wiki-pass")
	revs := home.remote.server.Revisions()
	if len(revs) != 4 || revs[3].RestoredFrom != 1 {
		t.Fatalf("revisions %+v", revs)
	}
	home.restore(3)
	home.want(5, "third-pass")
	// The other device had none of the new revisions.
	travel.sync()
	travel.want(5, "third-pass")
	home.restoreErr(99, vault.ErrNotFound)
}

// TestRestoreAgain stops a restoration after the server made the revision.
func TestRestoreAgain(t *testing.T) {
	home, _ := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	home.remote.after["restore"] = func() error { return replica.ErrUnavailable }
	home.restoreErr(1, replica.ErrUnavailable)
	home.want(2, "second-pass")
	home.syncErr(replica.ErrOldData)
	home.restore(1)
	home.want(3, "wiki-pass")
	if home.remote.calls["restore"] != 1 {
		t.Errorf("%d restorations on the server", home.remote.calls["restore"])
	}
}

// TestRestoreOnAnotherDevice accepts a revision that another device
// restored.
func TestRestoreOnAnotherDevice(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	travel.sync()
	home.restore(1)
	travel.syncErr(replica.ErrOldData)
	travel.restore(3)
	travel.want(3, "wiki-pass")
}

func TestRestoreStops(t *testing.T) {
	home, travel := diverge(t)
	home.remote.before["revisions"] = func() error { return errBroken }
	home.restoreErr(1, errBroken)
	delete(home.remote.before, "revisions")
	lock := dbfile.LockFiles(home.path)[0]
	must(t, os.WriteFile(lock, nil, fileMode))
	home.restoreErr(1, replica.ErrBusy)
	must(t, os.Remove(lock))
	home.restoreErr(1, replica.ErrUnresolved)
	if got := home.remote.calls["restore"]; got != 0 {
		t.Errorf("%d restorations on the server", got)
	}
	// A password manager opens the file after the server made the revision.
	lock = dbfile.LockFiles(travel.path)[0]
	travel.remote.after["restore"] = func() error { return os.WriteFile(lock, nil, fileMode) }
	travel.restoreErr(1, replica.ErrBusy)
	travel.want(2, "travel-pass")
	// The file is open only directly before the replacement.
	must(t, os.Remove(lock))
	travel.remote.after["download"] = func() error { return os.WriteFile(lock, nil, fileMode) }
	travel.restoreErr(1, replica.ErrBusy)
	travel.want(2, "travel-pass")
}

// TestRestoreChecksFirst does not publish a suspicious local file.
func TestRestoreChecksFirst(t *testing.T) {
	home, _ := pair(t)
	first := home.bytes()
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	home.edit(set("wiki", "Password", "third-pass"))
	home.sync()
	home.write(first)
	home.restoreErr(2, replica.ErrOldLocal)
	if got := home.remote.calls["restore"]; got != 0 {
		t.Errorf("%d restorations on the server", got)
	}
}

// evil returns another database with another key.
func evil(t *testing.T) []byte {
	t.Helper()
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	db.Credentials = gkp.NewPasswordCredentials("attacker")
	path := filepath.Join(t.TempDir(), "evil.kdbx")
	must(t, kdbxfile.Save(db, path))
	data, err := os.ReadFile(path)
	must(t, err)
	return data
}

// TestRestoreWithoutTrust checks a server that sends other data than the
// user selected.
func TestRestoreWithoutTrust(t *testing.T) {
	home, _ := pair(t)
	home.unlocked = true
	for _, secret := range []string{"second-pass", "third-pass"} {
		home.edit(set("wiki", "Password", secret))
		home.sync()
	}
	_, err := home.service.Restore(context.Background(), 2, home.digest(1))
	wantErr(t, err, replica.ErrNotRestored)
	honest := home.service.Remote
	home.service.Remote = otherRevision{home.remote}
	home.restoreErr(2, replica.ErrNotRestored)
	home.service.Remote = honest
	home.want(3, "third-pass")
	// The user must first accept what the server did.
	home.restoreErr(2, replica.ErrOldData)
	home.restore(4)
	home.want(4, "wiki-pass")
	home.restore(2)
	home.want(5, "second-pass")
	home.remote.after["restore"] = func() error { home.publish(evil(t)); return nil }
	_, err = home.service.Restore(context.Background(), 3, home.digest(3))
	if err == nil {
		t.Error("the server replaced the database without an error")
	}
	home.want(5, "second-pass")
}

// otherRevision restores the first revision for each number.
type otherRevision struct{ *remote }

func (other otherRevision) Restore(ctx context.Context, _ uint64, pre vault.Preconditions) (vault.Revision, error) {
	return other.remote.Restore(ctx, 1, pre)
}

// TestRestoreAfterANewRevision tells the user that another device was
// faster.
func TestRestoreAfterANewRevision(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	home.remote.after["restore"] = func() error {
		_, err := travel.service.Sync(context.Background(), client.Options{AcceptSHA: home.digest(3)})
		must(t, err)
		travel.edit(add("shop"))
		travel.sync()
		return nil
	}
	home.restoreErr(1, replica.ErrNotRestored)
	home.want(4, "wiki-pass")
}

// TestAcceptKeepsChanges accepts old data and keeps the local changes.
func TestAcceptKeepsChanges(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	travel.sync()
	home.restore(1)
	travel.edit(add("shop"))
	travel.restore(3)
	travel.want(4, "wiki-pass")
	if travel.field("shop", "Title") == "" || travel.remote.calls["restore"] != 0 {
		t.Error("the local change is gone")
	}
}

// TestRestoreTheLatestData selects a revision that the server has already.
func TestRestoreTheLatestData(t *testing.T) {
	home, _ := pair(t)
	home.edit(set("wiki", "Password", "second-pass"))
	home.sync()
	second := home.bytes()
	home.restore(1)
	home.write(second)
	home.restoreErr(1, replica.ErrOldLocal)
	if latest, _ := home.remote.server.Latest(); latest.Number != 3 {
		t.Errorf("revision %d, want 3", latest.Number)
	}
}

// TestSetupWithChecks connects again with the checks of the daemon.
func TestSetupWithChecks(t *testing.T) {
	home, _ := pair(t)
	home.unlocked = true
	home.publish(evil(t))
	before := home.bytes()
	lock := dbfile.LockFiles(home.path)[0]
	must(t, os.WriteFile(lock, nil, fileMode))
	opts := client.Options{Background: true}
	_, err := home.service.Setup(context.Background(), opts)
	wantErr(t, err, replica.ErrBusy)
	must(t, os.Remove(lock))
	if _, err = home.service.Setup(context.Background(), opts); err == nil {
		t.Error("the setup accepted another database")
	}
	if vault.Sum(home.bytes()) != vault.Sum(before) {
		t.Error("the local database changed")
	}
}

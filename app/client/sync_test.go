// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

func wantOps(t *testing.T, result client.Result, want ...replica.Operation) {
	t.Helper()
	if !slices.Equal(result.Operations, want) {
		t.Fatalf("operations %v, want %v", result.Operations, want)
	}
}

// TestOperations checks the four rows of the sync table. The transfers
// must not ask for a password.
func TestOperations(t *testing.T) {
	home, travel := pair(t)
	wantOps(t, home.sync())
	home.edit(add("shop"))
	result := home.sync()
	wantOps(t, result, replica.Upload)
	if result.Base.Revision != 2 || result.Base.SHA256 != vault.Sum(home.bytes()) {
		t.Fatalf("base %+v after the upload", result.Base)
	}
	wantOps(t, travel.sync(), replica.Download)
	if vault.Sum(travel.bytes()) != vault.Sum(home.bytes()) {
		t.Fatal("the devices have different files after a download")
	}
	if len(home.asked)+len(travel.asked) != 0 {
		t.Fatalf("a transfer asked for a password: %v %v", home.asked, travel.asked)
	}
	travel.edit(set("wiki", "Password", "travel-pass"))
	travel.sync()
	home.edit(set("mail", "Password", "home-pass"))
	result = home.sync()
	wantOps(t, result, replica.Merge, replica.Upload)
	if result.Base.Revision != 4 || result.Summary.Modified != 2 || len(home.asked) != 1 {
		t.Fatalf("merge result %+v, questions %v", result, home.asked)
	}
	if home.field("wiki", "Password") != "travel-pass" || home.field("mail", "Password") != "home-pass" {
		t.Fatal("the merge lost a change")
	}
	wantOps(t, travel.sync(), replica.Download)
}

func TestDeletionPropagates(t *testing.T) {
	home, travel := pair(t)
	travel.edit(remove("mail"))
	travel.sync()
	home.edit(add("shop"))
	home.sync()
	if home.field("mail", "Title") != "" || home.field("shop", "Title") == "" {
		t.Fatal("the merge did not delete mail or did not keep shop")
	}
}

// TestAcknowledge checks that the server gets the merge base, also after
// a failure, and only one time.
func TestAcknowledge(t *testing.T) {
	home, travel := pair(t)
	travel.edit(add("shop"))
	travel.sync()
	home.remote.before["acknowledge"] = func() error { return errBroken }
	result := home.sync()
	wantErr(t, result.AckError, errBroken)
	if home.state().Acknowledged == 2 {
		t.Fatal("the state has a revision that the server did not get")
	}
	delete(home.remote.before, "acknowledge")
	if result := home.sync(); result.AckError != nil || home.state().Acknowledged != 2 {
		t.Fatalf("the second sync did not acknowledge: %+v", result)
	}
	for _, registered := range home.remote.server.Devices() {
		if registered.Base != 2 {
			t.Fatalf("device %s has base %d", registered.Name, registered.Base)
		}
	}
	calls := home.remote.calls["acknowledge"]
	home.sync()
	if home.remote.calls["acknowledge"] != calls {
		t.Fatal("a sync without a change acknowledged again")
	}
}

// TestDryRun checks that a dry run changes no file and no revision.
func TestDryRun(t *testing.T) {
	home, travel := diverge(t)
	dry := func(dev *device) client.Result {
		before, state := vault.Sum(dev.bytes()), dev.state()
		latest, _ := dev.remote.server.Latest()
		result, err := dev.service.Sync(context.Background(), client.Options{DryRun: true})
		must(t, err)
		now, _ := dev.remote.server.Latest()
		if vault.Sum(dev.bytes()) != before || now.Number != latest.Number || dev.state().Base != state.Base ||
			dev.state().Conflict != nil || dev.state().Acknowledged != state.Acknowledged {
			t.Fatal("the dry run changed something")
		}
		snapshots, err := os.ReadDir(filepath.Join(dev.store.Dir, "snapshots"))
		must(t, err)
		if len(snapshots) != 1 {
			t.Fatalf("the dry run left %d snapshots", len(snapshots))
		}
		return result
	}
	if result := dry(home); result.Conflict == nil {
		t.Fatal("the dry run did not find the conflict")
	}
	travel.edit(add("shop"))
	wantOps(t, dry(travel), replica.Upload)
	travel.sync()
	home.write(homeBase(t, home))
	wantOps(t, dry(home), replica.Download)
	home.edit(add("bank"))
	wantOps(t, dry(home), replica.Merge)
	home.remote.before["upload"] = func() error { return errBroken }
	home.syncErr(errBroken)
}

func homeBase(t *testing.T, dev *device) []byte {
	t.Helper()
	data, err := dev.store.Snapshot(dev.state().Base.SHA256)
	must(t, err)
	return data
}

// TestRetryLimit checks the bounded retry with growing delays.
func TestRetryLimit(t *testing.T) {
	home, _ := pair(t)
	home.remote.before["latest"] = func() error { return replica.ErrUnavailable }
	home.remote.calls["latest"] = 0
	home.syncErr(replica.ErrUnavailable)
	if home.remote.calls["latest"] != 6 || len(home.delays) != 6 || home.delays[0] != 250*time.Millisecond ||
		home.delays[3] != 2*time.Second {
		t.Fatalf("%d calls with delays %v", home.remote.calls["latest"], home.delays)
	}
	home.delays = nil
	home.remote.before["latest"] = func() error { return vault.ErrUnauthorized }
	home.syncErr(vault.ErrUnauthorized)
	if len(home.delays) != 0 {
		t.Fatal("the sync tried again after an error that stays")
	}
}

func TestRetryStopsWithTheContext(t *testing.T) {
	home, _ := pair(t)
	home.remote.before["latest"] = func() error { return replica.ErrUnavailable }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := home.service.Sync(ctx, client.Options{})
	wantErr(t, err, context.Canceled)
	if len(home.delays) != 1 {
		t.Fatalf("%d delays after the context ended", len(home.delays))
	}
}

// TestStaleUpload publishes a revision between the check and the upload.
func TestStaleUpload(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("mail", "Password", "home-pass"))
	travel.edit(set("wiki", "Password", "travel-pass"))
	home.remote.before["upload"] = func() error {
		delete(home.remote.before, "upload")
		travel.sync()
		return nil
	}
	wantOps(t, home.sync(), replica.Merge, replica.Upload)
	if home.field("wiki", "Password") != "travel-pass" || home.field("mail", "Password") != "home-pass" {
		t.Fatal("the retry lost a change")
	}
}

// TestBusyVault publishes a new revision before each upload.
func TestBusyVault(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("mail", "Password", "home-pass"))
	home.remote.before["upload"] = func() error {
		travel.edit(add("more"))
		travel.sync()
		return nil
	}
	result := home.syncErr(vault.ErrStale)
	wantOps(t, result, replica.Merge, replica.Merge, replica.Merge)
	travel.sync()
	if home.field("mail", "Password") != "home-pass" {
		t.Fatal("the local change is lost")
	}
}

// TestMergesWithoutEnd publishes a revision after each merge, so no
// step has an error.
func TestMergesWithoutEnd(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("mail", "Password", "home-pass"))
	home.remote.before["latest"] = func() error {
		travel.edit(add("more"))
		travel.sync()
		return nil
	}
	if result := home.syncErr(vault.ErrStale); len(result.Operations) != 6 {
		t.Fatalf("operations %v, want 6 merges", result.Operations)
	}
}

// TestLocalChangeDuringDownload saves the file while the download runs.
func TestLocalChangeDuringDownload(t *testing.T) {
	home, travel := pair(t)
	travel.edit(set("wiki", "Password", "travel-pass"))
	travel.sync()
	home.remote.after["download"] = func() error {
		delete(home.remote.after, "download")
		home.edit(set("mail", "Password", "home-pass"))
		return nil
	}
	wantOps(t, home.sync(), replica.Merge, replica.Upload)
	if home.field("wiki", "Password") != "travel-pass" || home.field("mail", "Password") != "home-pass" {
		t.Fatal("a change is lost")
	}
}

// TestRevisionGone deletes the latest revision before the download.
func TestRevisionGone(t *testing.T) {
	home, travel := pair(t)
	travel.edit(add("shop"))
	travel.sync()
	home.remote.before["download"] = func() error {
		delete(home.remote.before, "download")
		return vault.ErrNotFound
	}
	wantOps(t, home.sync(), replica.Download)
}

// TestLostUploadResponse checks that a lost response makes no second
// revision and no false conflict.
func TestLostUploadResponse(t *testing.T) {
	home, travel := pair(t)
	home.edit(set("wiki", "Password", "first"))
	home.remote.after["upload"] = func() error { return errBroken }
	home.syncErr(errBroken)
	delete(home.remote.after, "upload")
	wantOps(t, home.sync())
	if state := home.state(); state.Base.Revision != 2 || state.Uploading != "" {
		t.Fatalf("state %+v after the recovery", state)
	}
	home.remote.after["upload"] = func() error { return errBroken }
	home.edit(set("wiki", "Password", "second"))
	home.syncErr(errBroken)
	delete(home.remote.after, "upload")
	home.edit(set("wiki", "Password", "third"))
	travel.sync()
	travel.edit(set("mail", "Password", "travel-pass"))
	travel.sync()
	home.remote.before["revisions"] = func() error { return errBroken }
	home.syncErr(errBroken)
	delete(home.remote.before, "revisions")
	wantOps(t, home.sync(), replica.Merge, replica.Upload)
	if home.field("wiki", "Password") != "third" || home.field("mail", "Password") != "travel-pass" {
		t.Fatal("the merge after a lost response is wrong")
	}
}

// TestBadLocalDatabase checks that damage never goes to the server.
func TestBadLocalDatabase(t *testing.T) {
	home, _ := pair(t)
	good := home.bytes()
	for name, data := range map[string][]byte{
		"empty": {}, "truncated": good[:len(good)/2], "text": []byte("this is not a database"),
	} {
		home.write(data)
		home.syncErr(replica.ErrCorrupt)
		if latest, _ := home.remote.server.Latest(); latest.Number != 1 {
			t.Fatalf("%s: the server has the damaged database", name)
		}
		if vault.Sum(home.bytes()) != vault.Sum(data) {
			t.Fatalf("%s: the sync changed the local file", name)
		}
	}
	must(t, os.Remove(home.path))
	home.syncErr(replica.ErrMissing)
	if _, err := os.Stat(home.path); err == nil {
		t.Fatal("the sync made a new file for a missing database")
	}
}

// TestBadRemoteDatabase checks that a damaged revision replaces nothing.
func TestBadRemoteDatabase(t *testing.T) {
	home, travel := pair(t)
	before := vault.Sum(home.bytes())
	travel.edit(add("shop"))
	travel.sync()
	home.remote.corrupt = true
	home.syncErr(vault.ErrDigest)
	home.remote.corrupt = false
	travel.remote.wrongUpload = true
	travel.edit(add("more"))
	travel.syncErr(vault.ErrDigest)
	latest, err := home.remote.server.Latest()
	must(t, err)
	_, err = home.remote.server.Upload(vault.Upload{
		Device: travel.remote.device, Data: []byte("junk"), Digest: vault.FormatDigest(vault.Sum([]byte("junk"))),
		Preconditions: vault.Preconditions{IfMatch: latest.ETag()},
	})
	must(t, err)
	home.syncErr(replica.ErrCorrupt)
	if vault.Sum(home.bytes()) != before {
		t.Fatal("a bad revision replaced the local database")
	}
}

// TestMasterKeyChange checks that a new master key survives a merge.
func TestMasterKeyChange(t *testing.T) {
	home, travel := pair(t)
	rekey := func(dev *device, next string) {
		db := dev.open()
		db.Credentials = gkp.NewPasswordCredentials(next)
		must(t, kdbxfile.Save(db, dev.path))
		dev.password = next
	}
	rekey(travel, newPassword)
	travel.sync()
	home.edit(add("shop"))
	home.askBoth()
	home.syncErr(replica.ErrNewKey)
	_, err := home.service.Sync(context.Background(), client.Options{AcceptKey: true})
	must(t, err)
	home.password = newPassword
	if home.field("shop", "Title") != "shop" {
		t.Fatal("the merged database does not use the new key")
	}
}

// askBoth makes the device answer with the old and the new password.
func (dev *device) askBoth() {
	dev.service.Databases = &kdbxfile.Unlocker{Ask: func(string, int) ([]*gkp.DBCredentials, error) {
		return []*gkp.DBCredentials{
			gkp.NewPasswordCredentials(password), gkp.NewPasswordCredentials(newPassword),
		}, nil
	}}
}

func TestBusyDatabase(t *testing.T) {
	home, travel := pair(t)
	lock := dbfile.LockFiles(home.path)[0]
	must(t, os.WriteFile(lock, nil, fileMode))
	idle := client.Options{Background: true}
	// An upload does not change the file, so it is safe.
	home.edit(add("bank"))
	result, err := home.service.Sync(context.Background(), idle)
	must(t, err)
	if !slices.Equal(result.Operations, []replica.Operation{replica.Upload}) {
		t.Fatalf("operations %v", result.Operations)
	}
	travel.sync()
	travel.edit(add("shop"))
	travel.sync()
	for _, change := range []func(){func() {}, func() { home.edit(add("news")) }} {
		change()
		before := home.bytes()
		_, err = home.service.Sync(context.Background(), idle)
		wantErr(t, err, replica.ErrBusy)
		if !bytes.Equal(home.bytes(), before) || home.remote.calls["download"] != 0 {
			t.Fatal("the sync used the remote database")
		}
	}
	// The user starts this sync, so it does not look at the lock file.
	home.sync()
	if home.field("shop", "Title") != "shop" {
		t.Fatal("the remote change is missing")
	}
}

func TestInSync(t *testing.T) {
	home, _ := pair(t)
	check := func(name string, service client.Service, number uint64, want bool) {
		t.Helper()
		if got := service.InSync(number); got != want {
			t.Errorf("%s: %t, want %t", name, got, want)
		}
	}
	check("no change", home.service, 0, true)
	check("same revision", home.service, 1, true)
	check("new revision", home.service, 2, false)
	other := home.service
	other.Server = "https://two"
	check("other server", other, 0, false)
	other = home.service
	other.Database = filepath.Join(home.dir, "copy.kdbx")
	must(t, os.WriteFile(other.Database, home.bytes(), fileMode))
	check("other path", other, 0, false)
	before := home.bytes()
	home.edit(add("bank"))
	check("local change", home.service, 0, false)
	home.write(before)
	check("change is gone", home.service, 0, true)
	must(t, os.Remove(home.path))
	check("missing file", home.service, 0, false)
	home.write(before)
	must(t, home.store.Delete())
	check("no link", home.service, 0, false)
}

func TestBackgroundDoesNotWait(t *testing.T) {
	home, _ := pair(t)
	home.remote.before["latest"] = func() error { return replica.ErrUnavailable }
	_, err := home.service.Sync(context.Background(), client.Options{Background: true})
	wantErr(t, err, replica.ErrUnavailable)
	if len(home.delays) != 0 {
		t.Fatalf("delays %v, want none", home.delays)
	}
}

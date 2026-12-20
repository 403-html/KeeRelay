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

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
)

// background syncs like the daemon.
func (dev *device) background() error {
	_, err := dev.service.Sync(context.Background(), client.Options{Background: true})
	return err
}

func (dev *device) backups(pattern string) [][]byte {
	dev.t.Helper()
	names, err := filepath.Glob(filepath.Join(dev.dir, "backups", pattern))
	must(dev.t, err)
	var list [][]byte
	for _, name := range names {
		data, err := os.ReadFile(name)
		must(dev.t, err)
		list = append(list, data)
	}
	return list
}

// release makes a new revision on the server, like a hostile server.
func (dev *device) release(number int) {
	dev.t.Helper()
	dev.edit(set("mail", "Password", string(rune('a'+number))))
	dev.sync()
}

// TestFlood checks that many revisions stop the daemon and keep the last
// version of the user.
func TestFlood(t *testing.T) {
	home, travel := pair(t)
	home.edit(add("bank"))
	home.sync()
	mine := home.bytes()
	travel.sync()
	for i := range 3 {
		travel.release(i)
		must(t, home.background())
	}
	travel.release(3)
	downloads := home.remote.calls["download"]
	wantErr(t, home.background(), replica.ErrFlood)
	home.offset = time.Hour
	home.restart()
	wantErr(t, home.background(), replica.ErrFlood)
	if home.remote.calls["download"] != downloads {
		t.Error("the daemon downloads after the stop")
	}
	// The user looks at the database and accepts the revision.
	wantOps(t, home.sync(), replica.Download)
	travel.release(4)
	must(t, home.background())
	for i := range 12 {
		travel.release(5 + i)
		home.sync()
	}
	isMine := func(data []byte) bool { return bytes.Equal(data, mine) }
	if !slices.ContainsFunc(home.backups("*.kdbx"), isMine) {
		t.Error("the version of the user is not in the backups")
	}
	received := home.backups("*-received.kdbx")
	if len(received) == 0 || slices.ContainsFunc(received, isMine) {
		t.Error("the backups have the wrong kind")
	}
}

// TestNoFloodWithThePassword checks each revision with the password.
func TestNoFloodWithThePassword(t *testing.T) {
	home, travel := pair(t)
	home.unlocked = true
	for i := range 5 {
		travel.release(i)
		must(t, home.background())
	}
	if len(home.state().Replaced) != 0 {
		t.Error("checked downloads count for the limit")
	}
	travel.create()
	travel.sync()
	before := home.bytes()
	wantErr(t, home.background(), replica.ErrUnrelated)
	home.password = "wrong"
	home.restart()
	wantErr(t, home.background(), replica.ErrCredentials)
	if !bytes.Equal(home.bytes(), before) {
		t.Error("the daemon replaced the file with another database")
	}
}

// TestAccidentalUpload puts wrong files at the path of the database.
func TestAccidentalUpload(t *testing.T) {
	home, _ := pair(t)
	first := home.bytes()
	home.edit(func(root *gkp.Group) {
		for range 200 {
			add("a long title for a larger file")(root)
		}
	})
	large := home.bytes()
	must(t, home.background())
	refused := func(want error) {
		t.Helper()
		uploads := home.remote.calls["upload"]
		wantErr(t, home.background(), want)
		if home.remote.calls["upload"] != uploads {
			t.Error("the daemon published the file")
		}
	}
	home.write(first)
	refused(replica.ErrOldLocal)
	home.create()
	refused(replica.ErrSmaller)
	home.unlocked = true
	refused(replica.ErrUnrelated)
	home.write(large)
	home.edit(func(root *gkp.Group) { root.Entries = root.Entries[:1] })
	must(t, home.background())
	// The user can publish each of these files.
	home.write(first)
	wantOps(t, home.sync(), replica.Upload)
}

// TestSmallerLimit uploads a file with exactly half of the size.
func TestSmallerLimit(t *testing.T) {
	home, _ := pair(t)
	size := len(home.bytes())
	home.service.Databases = anyFile{home.service.Databases}
	half := bytes.Repeat([]byte("x"), (size+1)/2)
	home.write(half[1:])
	wantErr(t, home.background(), replica.ErrSmaller)
	home.write(half)
	must(t, home.background())
}

// anyFile accepts each content.
type anyFile struct{ client.Databases }

func (anyFile) Check([]byte) error { return nil }

func TestTruncatedVersion3(t *testing.T) {
	server := newServer(t)
	home := newDevice(t, server, "home")
	db := gkp.NewDatabase()
	db.Credentials = gkp.NewPasswordCredentials(password)
	must(t, kdbxfile.Save(db, home.path))
	home.setup()
	home.unlocked = true
	data := home.bytes()
	home.write(data[:len(data)-160])
	wantErr(t, home.background(), replica.ErrCorrupt)
	if home.remote.calls["upload"] != 1 {
		t.Error("the daemon published a truncated file")
	}
}

func TestFirstUploadInTheBackground(t *testing.T) {
	home := newDevice(t, newServer(t), "home")
	home.create()
	must(t, home.store.Save(replica.State{Version: replica.StateVersion, Server: "https://one", Database: home.path}))
	must(t, home.background())
	if home.state().Base.Revision != 1 {
		t.Error("the first revision is not on the server")
	}
}

func TestGuardsWithoutTheAncestor(t *testing.T) {
	home, _ := pair(t)
	must(t, os.RemoveAll(filepath.Join(home.store.Dir, "snapshots")))
	home.remote.before["download"] = func() error { return errBroken }
	home.edit(add("bank"))
	wantErr(t, home.background(), errBroken)
}

// TestConflictThatTheUserDidNotSee changes a conflict in the background.
func TestConflictThatTheUserDidNotSee(t *testing.T) {
	home, travel := diverge(t)
	must(t, home.background())
	_, err := home.service.Conflicts()
	must(t, err)
	must(t, home.background())
	_, err = home.service.Resolve(nil)
	must(t, err)
	travel.edit(set("mail", "Password", "new"))
	travel.sync()
	must(t, home.background())
	_, err = home.service.Resolve(nil)
	wantErr(t, err, replica.ErrNotShown)
}

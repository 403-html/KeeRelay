// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package fsstore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

func newStore(t *testing.T) Revisions {
	t.Helper()
	store := Revisions{Dir: t.TempDir()}
	if err := store.Recover(); err != nil {
		t.Fatal(err)
	}
	return store
}

func revision(number uint64) vault.Revision {
	return vault.Revision{
		Number: number, SHA256: "abc", Size: 4, Device: "dev",
		Created: time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC), Parent: number - 1,
	}
}

func TestWriteListRead(t *testing.T) {
	store := newStore(t)
	for _, number := range []uint64{1, 2} {
		if err := store.Write(revision(number), []byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	revs, err := store.List()
	if err != nil || len(revs) != 2 || revs[0] != revision(1) || revs[1] != revision(2) {
		t.Fatalf("List() = %+v, %v", revs, err)
	}
	if data, err := store.Read(2); err != nil || string(data) != "data" {
		t.Fatalf("Read() = %q, %v", data, err)
	}
}

func TestDelete(t *testing.T) {
	store := newStore(t)
	for _, number := range []uint64{1, 2} {
		if err := store.Write(revision(number), []byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Delete(1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(1); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Read() after Delete() error = %v", err)
	}
	if revs, _ := store.List(); len(revs) != 1 {
		t.Fatalf("List() after Delete() = %+v", revs)
	}
	if err := store.Delete(1); err != nil {
		t.Fatalf("second Delete() error = %v", err)
	}
}

// TestDeleteWithAMissingFile deletes what is left of a revision.
func TestDeleteWithAMissingFile(t *testing.T) {
	for _, ext := range []string{metaExt, blobExt} {
		store := newStore(t)
		if err := store.Write(revision(1), []byte("data")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(store.path(1, ext)); err != nil {
			t.Fatal(err)
		}
		if err := store.Delete(1); err != nil {
			t.Fatalf("Delete() without %s: %v", ext, err)
		}
		if left, _ := os.ReadDir(store.dir()); len(left) != 0 {
			t.Errorf("%d files are left without %s", len(left), ext)
		}
	}
}

func TestDeleteReportsOtherErrors(t *testing.T) {
	store := newStore(t)
	if err := os.MkdirAll(filepath.Join(store.path(1, metaExt), "file"), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(1); err == nil {
		t.Fatal("Delete() of a directory with a file did not fail")
	}
}

func TestRevisionsAreImmutable(t *testing.T) {
	store := newStore(t)
	if err := store.Write(revision(1), []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(revision(1), []byte("two")); !errors.Is(err, ErrExists) {
		t.Fatalf("second Write() error = %v", err)
	}
	if data, _ := store.Read(1); string(data) != "one" {
		t.Fatalf("Read() = %q", data)
	}
}

func TestRecoverRemovesInterruptedWrites(t *testing.T) {
	store := newStore(t)
	if err := store.Write(revision(1), []byte("one")); err != nil {
		t.Fatal(err)
	}
	orphan := store.path(2, blobExt)
	temp := filepath.Join(store.dir(), ".x.kdbx.tmp-123")
	rootTemp := filepath.Join(store.Dir, ".devices.json.tmp-9")
	other := filepath.Join(store.dir(), "README")
	for _, path := range []string{orphan, temp, rootTemp, other} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(store.Dir, "sub.tmp-1"), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := store.Recover(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{orphan, temp, rootTemp} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", path)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("Recover() removed a file that is not a remain: %v", err)
	}
	if revs, _ := store.List(); len(revs) != 1 {
		t.Fatalf("List() = %+v", revs)
	}
}

func TestListRejectsBadMetadata(t *testing.T) {
	cases := map[string]string{
		"00000000000000000001.json": `{"format":1,"revision":2}`,
		"00000000000000000003.json": `{"format":2,"revision":3}`,
		"00000000000000000004.json": `not json`,
		"abc.json":                  `{}`,
	}
	for name, content := range cases {
		store := newStore(t)
		if err := os.WriteFile(filepath.Join(store.dir(), name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.List(); err == nil {
			t.Errorf("List() accepted %s", name)
		}
	}
}

func TestMissingDirectory(t *testing.T) {
	store := Revisions{Dir: filepath.Join(t.TempDir(), "missing")}
	if _, err := store.List(); err == nil {
		t.Fatal("List() without a directory did not fail")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Revisions{Dir: file}).Recover(); err == nil {
		t.Fatal("Recover() on a file did not fail")
	}
}

func TestDevices(t *testing.T) {
	store := Devices{Dir: filepath.Join(t.TempDir(), "data")}
	devices, err := store.Load()
	if err != nil || devices != nil {
		t.Fatalf("Load() of a new store = %v, %v", devices, err)
	}
	want := []vault.Device{{DeviceID: "a1", Name: "laptop", TokenHash: "f00", Base: 3}}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || len(got) != 1 || got[0].DeviceID != "a1" || got[0].Base != 3 {
		t.Fatalf("Load() = %+v, %v", got, err)
	}
	path := filepath.Join(store.Dir, devicesFile)
	if err := os.WriteFile(path, []byte(`{"format":9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("Load() accepted an unknown format")
	}
}

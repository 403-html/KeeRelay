// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
)

func newDB() *gkp.Database {
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	db.Credentials = gkp.NewPasswordCredentials("pw")
	return db
}

func TestSaveUsesNewSeeds(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.kdbx"), filepath.Join(dir, "b.kdbx")
	db := newDB()
	if err := kdbxfile.Save(db, first); err != nil {
		t.Fatal(err)
	}
	seed := bytes.Clone(db.Header.FileHeaders.MasterSeed)
	encryptionIV := bytes.Clone(db.Header.FileHeaders.EncryptionIV)
	if err := kdbxfile.Save(db, second); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(seed, db.Header.FileHeaders.MasterSeed) ||
		bytes.Equal(encryptionIV, db.Header.FileHeaders.EncryptionIV) {
		t.Fatal("seed or IV did not change")
	}
	got, err := kdbxfile.Open(second, gkp.NewPasswordCredentials("pw"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Content.Root.Groups[0].Entries[0].GetTitle() != "Sample Entry" {
		t.Fatal("content changed")
	}
}

func TestSaveRefusesInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.kdbx")
	if err := kdbxfile.Save(newDB(), path); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.kdbx")
	if err := os.Link(path, link); err != nil {
		t.Skip("no hard links:", err)
	}
	for _, out := range []string{path, link, dir + "/./a.kdbx"} {
		if err := kdbxfile.Save(newDB(), out, path); !errors.Is(err, atomicfile.ErrSameFile) {
			t.Fatalf("%s: err %v, want ErrSameFile", out, err)
		}
	}
}

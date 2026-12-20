// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux || darwin || windows

package fsstore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockRefusesASecondServer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	first, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); !errors.Is(err, ErrLocked) {
		t.Fatalf("second Lock() error = %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Lock(dir)
	if err != nil {
		t.Fatalf("Lock() after a release error = %v", err)
	}
	_ = again.Close()
}

func TestLockNeedsADirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(filepath.Join(file, "data")); err == nil {
		t.Fatal("Lock() under a file did not fail")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, lockName), dirMode); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); err == nil {
		t.Fatal("Lock() with a directory as the lock file did not fail")
	}
}

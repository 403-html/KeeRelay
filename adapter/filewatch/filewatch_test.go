// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package filewatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const (
	patience = 10 * time.Second
	recheck  = 20 * time.Millisecond
	quiet    = 100 * time.Millisecond
)

type probe struct {
	t        *testing.T
	path     atomic.Pointer[string]
	changes  chan struct{}
	failures chan error
}

func start(t *testing.T, path string) *probe {
	t.Helper()
	probe := &probe{t: t, changes: make(chan struct{}, 1000), failures: make(chan error, 1000)}
	probe.path.Store(&path)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watcher{
			Paths:   func() []string { return []string{*probe.path.Load()} },
			Changed: func() { probe.changes <- struct{}{} },
			Failed:  func(err error) { probe.failures <- err },
			Recheck: recheck,
		}.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return probe
}

func (probe *probe) want(text string) {
	probe.t.Helper()
	select {
	case <-probe.changes:
	case <-time.After(patience):
		probe.t.Fatalf("no event: %s", text)
	}
	probe.drain()
}

// drain takes the events until there is a quiet time.
func (probe *probe) drain() {
	for {
		select {
		case <-probe.changes:
		case <-time.After(quiet):
			return
		}
	}
}

func (probe *probe) wantNone(text string) {
	probe.t.Helper()
	select {
	case <-probe.changes:
		probe.t.Fatalf("event: %s", text)
	case <-time.After(quiet):
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rename(t *testing.T, from, dest string) {
	t.Helper()
	if err := os.Rename(from, dest); err != nil {
		t.Fatal(err)
	}
}

func TestEvents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vault.kdbx")
	write(t, path, "one")
	probe := start(t, path)
	probe.want("the start")
	write(t, path, "two")
	probe.want("a write")
	write(t, filepath.Join(dir, "new.tmp"), "three")
	probe.wantNone("another file")
	rename(t, filepath.Join(dir, "new.tmp"), path)
	probe.want("a replacement")
	rename(t, path, filepath.Join(dir, "old.kdbx"))
	probe.want("a rename")
	write(t, path, "four")
	probe.want("a new file")
}

func TestLinkedFile(t *testing.T) {
	path, link := filepath.Join(t.TempDir(), "vault.kdbx"), filepath.Join(t.TempDir(), "link.kdbx")
	write(t, path, "one")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	probe := start(t, link)
	probe.want("the start")
	write(t, path, "two")
	probe.want("a write to the target")
}

func TestMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "drive")
	path := filepath.Join(dir, "vault.kdbx")
	probe := start(t, path)
	if err := <-probe.failures; !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error %v", err)
	}
	probe.wantNone("a missing directory")
	for _, text := range []string{"one", "two"} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		probe.want("the directory is there")
		write(t, path, text)
		probe.want("a write")
		rename(t, dir, dir+text)
	}
}

func TestNewPath(t *testing.T) {
	dir := t.TempDir()
	probe := start(t, filepath.Join(dir, "vault.kdbx"))
	probe.want("the start")
	other := filepath.Join(dir, "other.kdbx")
	probe.path.Store(&other)
	probe.want("a new path")
	write(t, other, "one")
	probe.want("a write to the new path")
}

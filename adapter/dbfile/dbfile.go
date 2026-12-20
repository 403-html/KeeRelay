// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package dbfile reads and replaces the local database of a device. It
// makes a backup before it replaces a file.
package dbfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Names and limits of the backups.
const (
	backupExt = ".kdbx"
	lockExt   = ".lock"
	// receivedExt marks data that came from the server without a merge.
	receivedExt = "-received" + backupExt
	timeFormat  = "20060102T150405.000000000Z"
	maxBackups  = 10
	// maxReceived is more than the unchecked downloads of two days.
	maxReceived = 50
	maxDays     = 30
	dayLength   = len("20060102")
	dirMode     = 0o700
)

// Store implements the client.Files port.
type Store struct {
	// Backups is the directory for the replaced databases.
	Backups string
	// Now is for tests. Nil uses the clock.
	Now func() time.Time
}

// Read returns the data of the database, or replica.ErrMissing.
func (store Store) Read(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", replica.ErrMissing, path)
	}
	return data, busy(err)
}

// Idle returns replica.ErrBusy if there is a lock file of a password
// manager. KeePass and KeePassXC use different names for it.
func (store Store) Idle(path string) error {
	paths := []string{path}
	if target, err := filepath.EvalSymlinks(path); err == nil && target != path {
		paths = append(paths, target)
	}
	for _, name := range paths {
		for _, lock := range LockFiles(name) {
			if _, err := os.Lstat(lock); err == nil {
				return fmt.Errorf("%w: there is a lock file %s", replica.ErrBusy, lock)
			}
		}
	}
	return nil
}

// LockFiles returns the possible lock files of a database.
func LockFiles(path string) []string {
	dir, name := filepath.Split(path)
	return []string{path + lockExt, filepath.Join(dir, "."+name+lockExt)}
}

// Stamp returns a text that changes when a program writes the file. It is
// empty if there is no file.
func (store Store) Stamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
}

// Create writes a new database. It never replaces a file.
func (store Store) Create(path string, data []byte) error {
	check := func(*os.File) error {
		_, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err == nil {
			return fmt.Errorf("%w: %s", replica.ErrExists, path)
		}
		return err
	}
	if err := check(nil); err != nil {
		return err
	}
	return atomicfile.WriteChecked(path, writer(data), check)
}

// Replace makes a backup of the database and replaces it. It compares
// the digest of the old file again directly before the rename.
func (store Store) Replace(replacement replica.Replacement) error {
	// A rename on a symbolic link would replace the link.
	path, err := filepath.EvalSymlinks(replacement.Path)
	if errors.Is(err, os.ErrNotExist) {
		return replica.ErrLocalChanged
	}
	if err != nil {
		return err
	}
	if _, err := unchanged(path, replacement.OldSHA); err != nil {
		return err
	}
	return busy(atomicfile.WriteChecked(path, writer(replacement.Data), func(tmp *os.File) error {
		if err := copyMode(path, tmp); err != nil {
			return err
		}
		old, err := store.ready(path, replacement)
		if err != nil {
			return err
		}
		// The backup comes after the write, so a full disk makes no backup.
		if err := store.backup(old, replacement.Received); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		_, err = store.ready(path, replacement)
		return err
	}))
}

// ready returns the old data if the file can be replaced now.
func (store Store) ready(path string, replacement replica.Replacement) ([]byte, error) {
	if replacement.WhenIdle {
		if err := store.Idle(replacement.Path); err != nil {
			return nil, err
		}
	}
	return unchanged(path, replacement.OldSHA)
}

// Keep makes a backup of a received version that is not the local file.
func (store Store) Keep(data []byte) error { return store.backup(data, true) }

// busy marks an error from a file that another program holds open.
func busy(err error) error {
	if err != nil && inUse(err) {
		return fmt.Errorf("%w: %w", replica.ErrBusy, err)
	}
	return err
}

// unchanged returns the data of the file if it still has the digest.
func unchanged(path, sha string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, replica.ErrLocalChanged
	}
	if err != nil {
		return nil, err
	}
	if vault.Sum(data) != sha {
		return nil, replica.ErrLocalChanged
	}
	return data, nil
}

func copyMode(path string, tmp *os.File) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.Chmod(tmp.Name(), info.Mode().Perm())
}

// backup stores an old database and deletes old backups. It does nothing
// if the newest backup has the same data, for example after a failure.
func (store Store) backup(data []byte, isReceived bool) error {
	if err := os.MkdirAll(store.Backups, dirMode); err != nil {
		return err
	}
	own, received, err := store.list()
	if err != nil {
		return err
	}
	sha := vault.Sum(data)
	if all := append(slices.Clone(own), received...); len(all) > 0 && strings.Contains(slices.Max(all), sha) {
		return nil
	}
	now := time.Now
	if store.Now != nil {
		now = store.Now
	}
	ext := backupExt
	if isReceived {
		ext = receivedExt
	}
	name := now().UTC().Format(timeFormat) + "-" + sha + ext
	if err := atomicfile.Write(filepath.Join(store.Backups, name), writer(data)); err != nil {
		return err
	}
	return store.prune()
}

// list returns the backups of the user and the received backups.
func (store Store) list() (own, received []string, err error) {
	entries, err := os.ReadDir(store.Backups)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		// The name of a temporary file starts with a dot.
		if !strings.HasSuffix(name, backupExt) || len(name) <= dayLength || strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasSuffix(name, receivedExt) {
			received = append(received, name)
			continue
		}
		own = append(own, name)
	}
	return own, received, nil
}

// prune deletes old backups. A hostile server can send many revisions, so
// these have their own limit.
func (store Store) prune() error {
	own, received, err := store.list()
	if err != nil {
		return err
	}
	for _, name := range append(expired(own, maxBackups), expired(received, maxReceived)...) {
		if err := os.Remove(filepath.Join(store.Backups, name)); err != nil {
			return err
		}
	}
	return nil
}

// expired returns the backups to delete. It keeps the last backups, and
// the first backup of each day. The names start with the time.
func expired(names []string, limit int) []string {
	slices.Sort(names)
	var first, rest []string
	day := ""
	for _, name := range names[:max(0, len(names)-limit)] {
		if name[:dayLength] == day {
			rest = append(rest, name)
			continue
		}
		day = name[:dayLength]
		first = append(first, name)
	}
	return append(rest, first[:max(0, len(first)-maxDays)]...)
}

func writer(data []byte) func(io.Writer) error {
	return func(out io.Writer) error {
		_, err := out.Write(data)
		return err
	}
}

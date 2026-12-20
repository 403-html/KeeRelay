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
	old, err := unchanged(path, replacement.OldSHA)
	if err != nil {
		return err
	}
	if err := store.backup(old, replacement); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return busy(atomicfile.WriteChecked(path, writer(replacement.Data), func(tmp *os.File) error {
		if err := copyMode(path, tmp); err != nil {
			return err
		}
		if replacement.WhenIdle {
			if err := store.Idle(replacement.Path); err != nil {
				return err
			}
		}
		_, err := unchanged(path, replacement.OldSHA)
		return err
	}))
}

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

// backup stores the old database and deletes old backups.
func (store Store) backup(data []byte, replacement replica.Replacement) error {
	if err := os.MkdirAll(store.Backups, dirMode); err != nil {
		return err
	}
	now := time.Now
	if store.Now != nil {
		now = store.Now
	}
	name := now().UTC().Format(timeFormat) + "-" + replacement.OldSHA + backupExt
	if replacement.Received {
		name = strings.TrimSuffix(name, backupExt) + receivedExt
	}
	if err := atomicfile.Write(filepath.Join(store.Backups, name), writer(data)); err != nil {
		return err
	}
	return store.prune()
}

func (store Store) prune() error {
	entries, err := os.ReadDir(store.Backups)
	if err != nil {
		return err
	}
	// A hostile server can send many revisions. These have their own limit,
	// so they cannot push out the versions of the user.
	var own, received []string
	for _, entry := range entries {
		// The name of a temporary file starts with a dot.
		if strings.HasSuffix(entry.Name(), backupExt) && len(entry.Name()) > dayLength &&
			!strings.HasPrefix(entry.Name(), ".") {
			if strings.HasSuffix(entry.Name(), receivedExt) {
				received = append(received, entry.Name())
				continue
			}
			own = append(own, entry.Name())
		}
	}
	for _, name := range append(expired(own), expired(received)...) {
		if err := os.Remove(filepath.Join(store.Backups, name)); err != nil {
			return err
		}
	}
	return nil
}

// expired returns the backups to delete. It keeps the last backups, and
// the first backup of each day. The names start with the time.
func expired(names []string) []string {
	slices.Sort(names)
	var first, rest []string
	day := ""
	for _, name := range names[:max(0, len(names)-maxBackups)] {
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

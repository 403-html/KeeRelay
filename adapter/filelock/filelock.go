// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package filelock makes sure that only one process uses a directory.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Name and permissions of the lock file.
const (
	fileName = ".lock"
	dirMode  = 0o700
	fileMode = 0o600
)

// ErrLocked is returned when another process holds the directory.
var ErrLocked = errors.New("another process uses the directory")

// Lock makes the directory and takes an exclusive lock on it. Close the
// returned file to release the lock.
func Lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, fileName), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("%w: %s: %w", ErrLocked, dir, err)
	}
	return file, nil
}

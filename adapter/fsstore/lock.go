// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package fsstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// lockName is the lock file in the data directory.
const lockName = ".lock"

// ErrLocked is returned when another process holds the data directory.
var ErrLocked = errors.New("another server uses the data directory")

// Lock takes an exclusive lock on the data directory, so that two servers
// cannot write the same revision. Close the returned file to release it.
func Lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("%w: %s: %w", ErrLocked, dir, err)
	}
	return file, nil
}

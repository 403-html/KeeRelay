// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package fsstore

import (
	"errors"
	"fmt"
	"os"

	"github.com/403-html/keerelay/adapter/filelock"
)

// ErrLocked is returned when another process holds the data directory.
var ErrLocked = errors.New("another server uses the data directory")

// Lock takes an exclusive lock on the data directory, so that two servers
// cannot write the same revision. Close the returned file to release it.
func Lock(dir string) (*os.File, error) {
	file, err := filelock.Lock(dir)
	if errors.Is(err, filelock.ErrLocked) {
		return nil, fmt.Errorf("%w: %w", ErrLocked, err)
	}
	return file, err
}

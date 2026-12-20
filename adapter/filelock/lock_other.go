// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux && !darwin && !freebsd && !windows

package filelock

import "os"

// lockFile does nothing on platforms without a file lock.
func lockFile(*os.File) error { return nil }

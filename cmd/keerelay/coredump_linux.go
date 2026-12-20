// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package main

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// disableCoreDumps also clears the dumpable flag. The limit alone does not
// stop a crash handler that gets the dump through a pipe.
func disableCoreDumps() error {
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{}); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

// Package coredump keeps the memory of a process out of core dumps.
package coredump

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// Disable also clears the dumpable flag. The limit alone does not
// stop a crash handler that gets the dump through a pipe.
func Disable() error {
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{}); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

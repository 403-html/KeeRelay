// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

// Package coredump keeps the memory of a process out of core dumps.
package coredump

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// pipeLimit is a special limit. The kernel then also stops a dump to a
// crash handler through a pipe, and a file can have only 1 byte.
const pipeLimit = 1

// Disable also clears the dumpable flag. The child processes get the
// limit, so they can use Limit.
func Disable() error {
	if err := Limit(); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

// Limit stops core dumps, but the process stays dumpable. The desktop
// portal refuses a process that is not dumpable, so a GTK program needs it.
func Limit() error {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &limit); err != nil {
		return err
	}
	// A process cannot raise its hard limit. A limit of 0 is kept.
	size := min(limit.Max, pipeLimit)
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: size, Max: size})
}

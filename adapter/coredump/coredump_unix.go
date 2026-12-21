// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !windows && !linux

// Package coredump keeps the memory of a process out of core dumps.
package coredump

import "syscall"

// Disable sets the size limit of a core dump to 0.
func Disable() error {
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
}

// Limit is the same as Disable on these systems.
func Limit() error { return Disable() }

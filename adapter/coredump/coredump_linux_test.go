// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package coredump

import (
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// TestLimit keeps the process dumpable, so that the desktop portal can
// identify it, and still stops each core dump. A child of a process with
// a hard limit of 0 keeps that limit.
func TestLimit(t *testing.T) {
	for _, want := range []uint64{pipeLimit, pipeLimit, 0} {
		if want == 0 {
			if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{}); err != nil {
				t.Fatal(err)
			}
		}
		if err := Limit(); err != nil {
			t.Fatalf("limit %d: %v", want, err)
		}
		var limit syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &limit); err != nil {
			t.Fatal(err)
		}
		dumpable, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
		if limit.Cur != want || limit.Max != want || dumpable != 1 || err != nil {
			t.Errorf("limit %+v, want %d, dumpable %d, %v", limit, want, dumpable, err)
		}
	}
}

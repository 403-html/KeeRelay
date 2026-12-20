// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux || darwin

package ipc

import (
	"errors"
	"net"
	"os"
	"testing"
)

func TestPeer(t *testing.T) {
	if err := checkUser(os.Getuid()); err != nil {
		t.Error(err)
	}
	if err := checkUser(os.Getuid() + 1); !errors.Is(err, ErrPeer) {
		t.Errorf("error %v for another user", err)
	}
	left, right := net.Pipe()
	defer func() { _, _ = left.Close(), right.Close() }()
	if err := checkPeer(left); !errors.Is(err, ErrPeer) {
		t.Errorf("error %v for a connection without a user", err)
	}
}

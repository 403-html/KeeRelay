// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux || darwin

package ipc

import (
	"net"
	"os"
)

// checkPeer refuses a connection to a process of another user.
func checkPeer(conn net.Conn) error {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return ErrPeer
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return err
	}
	var user int
	var userErr error
	if err := raw.Control(func(descriptor uintptr) {
		user, userErr = peerUser(int(descriptor))
	}); err != nil {
		return err
	}
	if userErr != nil {
		return userErr
	}
	return checkUser(user)
}

func checkUser(user int) error {
	if user != os.Getuid() {
		return ErrPeer
	}
	return nil
}

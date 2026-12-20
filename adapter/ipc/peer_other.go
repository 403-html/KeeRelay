// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux && !darwin

package ipc

import "net"

// checkPeer does nothing here. The directory of the socket is in the
// profile of the user, and other users cannot open it.
func checkPeer(net.Conn) error { return nil }

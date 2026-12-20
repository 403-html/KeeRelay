// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux && !darwin

package ipc

import "net"

// checkPeer does nothing here. The default directory is in the profile of
// the user. docs/daemon.md has a warning for other directories.
func checkPeer(net.Conn) error { return nil }

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux

package desktop

// ShowsTray is always true, because the tray is a part of the system.
func (Desktop) ShowsTray() bool { return true }

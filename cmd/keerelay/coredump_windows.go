// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build windows

package main

// disableCoreDumps does nothing. Windows makes no full dump by default.
func disableCoreDumps() error { return nil }

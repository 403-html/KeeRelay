// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build windows

// Package coredump keeps the memory of a process out of core dumps.
package coredump

// Disable does nothing. Windows makes no full dump by default.
func Disable() error { return nil }

// Limit does nothing, like Disable.
func Limit() error { return nil }

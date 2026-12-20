// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !windows

package dbfile

// inUse is always false here. An open file does not block a rename.
func inUse(error) bool { return false }

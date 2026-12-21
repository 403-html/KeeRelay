// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux

// Command keerelay-ui shows the dialogs of "keerelay tray" in GTK windows.
// It works only on Linux. On other systems, "keerelay tray" uses the
// dialogs of the system.
package main

import (
	"fmt"
	"os"
)

func main() {
	_, _ = fmt.Fprintln(os.Stderr, "keerelay-ui: this program works only on Linux")
	os.Exit(1)
}

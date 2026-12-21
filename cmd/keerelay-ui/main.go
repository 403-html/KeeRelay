// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

// Command keerelay-ui shows the dialogs of "keerelay tray" in GTK windows.
// "keerelay tray" starts it for each task and sends the dialogs through a
// pipe. Without it, or without GTK 4, "keerelay tray" uses zenity.
package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/403-html/keerelay/adapter/coredump"
	"github.com/403-html/keerelay/adapter/gtkui"
)

// GTK runs only in the main thread.
func init() { runtime.LockOSThread() }

func main() {
	// The user types the master password in this program. Disable would
	// block the desktop portal, and GTK then has no settings of the desktop.
	if err := coredump.Limit(); err != nil {
		fail(fmt.Errorf("turn off core dumps: %w", err))
	}
	code, err := gtkui.Serve(os.Stdin, os.Stdout)
	if err != nil {
		fail(err)
	}
	os.Exit(code)
}

func fail(err error) {
	_, _ = fmt.Fprintf(os.Stderr, "keerelay-ui: %v\n", err)
	os.Exit(1)
}

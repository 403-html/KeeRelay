// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !windows

package main

import (
	"os"

	"golang.org/x/term"
)

// detachConsole does nothing. Only Windows makes a console for a program.
func detachConsole() {}

// fromDesktop reports if a file manager started the program: there is a
// display, but no terminal. Finder on macOS uses a terminal.
func fromDesktop() bool {
	display := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
	return display && !term.IsTerminal(int(os.Stdin.Fd())) && !term.IsTerminal(int(os.Stdout.Fd()))
}

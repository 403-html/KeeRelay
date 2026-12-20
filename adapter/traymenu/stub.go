// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build darwin && !cgo

// Package traymenu shows the icon and the menu in the system tray.
package traymenu

import (
	"errors"

	"github.com/403-html/keerelay/core/tray"
)

// errBuild tells how to build a program with a tray.
var errBuild = errors.New("this program has no tray. Build it with CGO_ENABLED=1 on macOS")

// Screen has no function without cgo.
type Screen struct {
	Clicked func(action tray.Action)
	last    []tray.Item
}

// Run always returns an error.
func (screen *Screen) Run(func(), func()) error { return errBuild }

// Quit does nothing.
func (screen *Screen) Quit() {}

// Show does nothing that the user can see.
func (screen *Screen) Show(menu tray.Menu) {
	if flat := flatten(menu.Items); len(flat) > 0 && len(screen.last) > 0 && same(flat[0], screen.last[0]) {
		return
	}
	screen.last = flatten(menu.Items)
}

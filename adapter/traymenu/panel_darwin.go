// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build cgo

package traymenu

import (
	"os/exec"
	"strings"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// systemPanel uses a Template icon, which macOS colors itself. A colored
// badge needs the style of the menu bar.
func systemPanel(icon tray.Icon) trayicon.Panel {
	if !trayicon.Colored(icon) {
		return trayicon.Template
	}
	style, err := exec.Command("defaults", "read", "-g", "AppleInterfaceStyle").Output()
	if err == nil && strings.Contains(string(style), "Dark") {
		return trayicon.Dark
	}
	return trayicon.Light
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package traymenu

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// systemPanel guesses the panel. The top bar of GNOME is dark, also in
// the light style. The panel of KDE has the colors of its scheme.
func systemPanel(tray.Icon) trayicon.Panel {
	desktop := os.Getenv("XDG_CURRENT_DESKTOP")
	if !strings.Contains(desktop, "KDE") {
		return trayicon.Dark
	}
	return kdePanel(kdeScheme())
}

// kdePanel returns the panel for a color scheme. Without a scheme, KDE
// uses Breeze, which is light.
func kdePanel(scheme string) trayicon.Panel {
	if strings.Contains(strings.ToLower(scheme), "dark") {
		return trayicon.Dark
	}
	return trayicon.Light
}

// kdeScheme reads the name of the color scheme in kdeglobals.
func kdeScheme() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	file, err := os.Open(filepath.Join(dir, "kdeglobals"))
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if scheme, ok := strings.CutPrefix(lines.Text(), "ColorScheme="); ok {
			return scheme
		}
	}
	return ""
}

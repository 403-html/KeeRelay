// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !darwin || cgo

package traymenu

import (
	"os"
	"strings"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// PanelVariable overrides the color of the panel: "light" or "dark".
const PanelVariable = "KEERELAY_TRAY_PANEL"

// panelFor returns the colors for the icon. The variable overrides the
// guess of the system.
func panelFor(icon tray.Icon) trayicon.Panel {
	switch strings.ToLower(os.Getenv(PanelVariable)) {
	case "light":
		return trayicon.Light
	case "dark":
		return trayicon.Dark
	}
	return systemPanel(icon)
}

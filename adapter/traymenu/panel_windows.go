// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package traymenu

import (
	"golang.org/x/sys/windows/registry"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

const themeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

// systemPanel reads the style of the taskbar. Without the value, the
// taskbar is dark.
func systemPanel(tray.Icon) trayicon.Panel {
	key, err := registry.OpenKey(registry.CURRENT_USER, themeKey, registry.QUERY_VALUE)
	if err != nil {
		return trayicon.Dark
	}
	defer func() { _ = key.Close() }()
	if light, _, err := key.GetIntegerValue("SystemUsesLightTheme"); err == nil && light == 1 {
		return trayicon.Light
	}
	return trayicon.Dark
}

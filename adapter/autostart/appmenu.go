// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package autostart

import (
	_ "embed"
	"path/filepath"
)

//go:embed keerelay.svg
var mark string

// AppMenu shows KeeRelay in the application menu of a Linux desktop.
type AppMenu struct {
	// Program is the absolute path of keerelay.
	Program string
	// Data is the data directory of the user, for example ~/.local/share.
	Data string
}

// Write adds the entry and its icon, or replaces them.
func (menu AppMenu) Write() error {
	icon := filepath.Join(menu.Data, "icons", "hicolor", "scalable", "apps", serviceName+".svg")
	if err := writeFile(icon, mark); err != nil {
		return err
	}
	return writeFile(filepath.Join(menu.Data, "applications", serviceName+".desktop"), menu.entry())
}

func (menu AppMenu) entry() string {
	return `[Desktop Entry]
Type=Application
Name=KeeRelay
Comment=Sync your KeePass database with your server
Exec=` + quoteExec(menu.Program) + ` tray -daemon
Icon=` + serviceName + `
Terminal=false
Categories=Utility;
Keywords=KeePass;password;sync;
`
}

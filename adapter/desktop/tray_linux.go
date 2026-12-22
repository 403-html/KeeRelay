// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package desktop

import "github.com/godbus/dbus/v5"

// watcher is the part of the desktop that knows the tray icons.
const (
	watcher     = "org.kde.StatusNotifierWatcher"
	watcherPath = "/StatusNotifierWatcher"
)

// ShowsTray reports if the desktop shows tray icons. GNOME needs an
// extension for this.
func (Desktop) ShowsTray() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	value, err := conn.Object(watcher, watcherPath).GetProperty(watcher + ".IsStatusNotifierHostRegistered")
	if err != nil {
		return false
	}
	shows, ok := value.Value().(bool)
	return ok && shows
}

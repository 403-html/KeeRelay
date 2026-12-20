// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package desktop

import "github.com/godbus/dbus/v5"

// Values of a notification. The server selects how long it stays.
const (
	notifyName = "org.freedesktop.Notifications"
	notifyPath = "/org/freedesktop/Notifications"
	noReplace  = uint32(0)
	autoExpire = int32(-1)
)

// Notify shows a notification. It calls the notification server directly,
// so it needs no other program.
func (Desktop) Notify(text string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	return conn.Object(notifyName, notifyPath).Call(notifyName+".Notify", 0, "KeeRelay", noReplace,
		"dialog-information", "KeeRelay", text, []string{}, map[string]dbus.Variant{}, autoExpire).Err
}

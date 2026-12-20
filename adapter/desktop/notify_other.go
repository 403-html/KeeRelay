// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux

package desktop

import "github.com/ncruces/zenity"

// Notify shows a notification.
func (Desktop) Notify(text string) error {
	return zenity.Notify(text, zenity.Title("KeeRelay"))
}

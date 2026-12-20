// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package traymenu

import "github.com/403-html/keerelay/core/tray"

// flatten returns all items, each parent before its children.
func flatten(items []tray.Item) []tray.Item {
	var flat []tray.Item
	for _, item := range items {
		flat = append(flat, item)
		flat = append(flat, flatten(item.Items)...)
	}
	return flat
}

// same compares two items without their children.
func same(left, right tray.Item) bool {
	return left.Title == right.Title && left.Hidden == right.Hidden &&
		left.Disabled == right.Disabled && left.Checked == right.Checked
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"slices"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/core/replica"
)

// AddCopy adds a copy of the vault on this computer, for example on a drive.
const (
	AddCopy Action = "add_copy"
	// RemoveCopy revokes the selected copy and deletes its settings. The
	// database file stays.
	RemoveCopy Action = "remove_copy"
)

// copyPrefix starts the action that selects a copy.
const copyPrefix = "copy-"

// CopyAction selects the copy with the index.
func CopyAction(index int) Action { return Action(copyPrefix + strconv.Itoa(index)) }

// CopyIndex returns the index of a CopyAction.
func CopyIndex(action Action) (int, bool) {
	text, ok := strings.CutPrefix(string(action), copyPrefix)
	index, err := strconv.Atoi(text)
	return index, ok && err == nil && index >= 0 && index < replica.MaxCopies
}

// severity orders the icons. The tray shows the icon of the copy that
// needs the user most.
var severity = []Icon{
	IconSynced, IconSyncing, IconPaused, IconOffline, IconWaiting, IconStopped, IconLocked, IconConflict, IconError,
}

// Combine puts one line for each copy before the menu of the selected
// copy. The first copy has the main settings. Without a server, it has no
// line if there are other copies. The number of items stays the same.
func Combine(names []string, menus []Menu, selected int) Menu {
	combined := menus[selected]
	worst := combined
	shown := Shown(menus)
	items := make([]Item, 0, replica.MaxCopies+len(combined.Items))
	for i := range replica.MaxCopies {
		item := Item{Action: CopyAction(i), Title: "-", Hidden: true, Checkbox: true}
		if slices.Contains(shown, i) && len(shown) > 1 {
			item.Title, item.Hidden, item.Checked = names[i]+": "+menus[i].State, false, i == selected
			if slices.Index(severity, menus[i].Icon) > slices.Index(severity, worst.Icon) {
				worst = menus[i]
			}
		}
		items = append(items, item)
	}
	combined.Icon, combined.Tooltip = worst.Icon, worst.Tooltip
	combined.Items = append(items, combined.Items...)
	return combined
}

// Shown returns the indexes of the copies that the menu shows.
func Shown(menus []Menu) []int {
	var shown []int
	for i, menu := range menus {
		if i > 0 || len(menus) == 1 || menu.State != notSetUp.name {
			shown = append(shown, i)
		}
	}
	return shown
}

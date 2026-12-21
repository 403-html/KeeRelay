// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !darwin || cgo

// Package traymenu shows the icon and the menu in the system tray.
package traymenu

import (
	"runtime"
	"strings"

	"fyne.io/systray"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// Screen implements the tray.Screen port. Run must run in the main
// goroutine.
type Screen struct {
	// Clicked gets the action of each click, in its own goroutine.
	Clicked func(action tray.Action)

	icons map[shown][]byte
	items []*systray.MenuItem
	last  []tray.Item
	icon  shown
}

// shown is an icon in the colors of a panel.
type shown struct {
	icon  tray.Icon
	panel trayicon.Panel
}

// Run shows the tray until Quit. ready runs in its own goroutine. After
// that, the program can call Show.
func (screen *Screen) Run(ready, done func()) error {
	systray.Run(ready, done)
	return nil
}

// Quit removes the icon. Run returns after it.
func (screen *Screen) Quit() { systray.Quit() }

// Show implements the tray.Screen port. Two calls must not run at the same
// time.
func (screen *Screen) Show(menu tray.Menu) {
	// The user can change the style of the desktop at any time.
	if icon := (shown{menu.Icon, panelFor(menu.Icon)}); icon != screen.icon {
		screen.icon = icon
		if data := screen.image(icon); icon.panel == trayicon.Template {
			systray.SetTemplateIcon(data, data)
		} else {
			systray.SetIcon(data)
		}
	}
	systray.SetTooltip(menu.Tooltip)
	if screen.items == nil {
		systray.SetTitle("KeeRelay")
		screen.build(menu.Items, nil)
	}
	flat := flatten(menu.Items)
	for i, item := range flat {
		// Each change goes to the panel, so send only real changes.
		if screen.items[i] != nil && (screen.last == nil || !same(screen.last[i], item)) {
			apply(screen.items[i], item)
		}
	}
	screen.last = flat
}

func (screen *Screen) image(icon shown) []byte {
	if data, ok := screen.icons[icon]; ok {
		return data
	}
	encode := trayicon.PNG
	if runtime.GOOS == "windows" {
		encode = trayicon.ICO
	}
	data, err := encode(icon.icon, icon.panel)
	if err != nil {
		return nil
	}
	if screen.icons == nil {
		screen.icons = map[shown][]byte{}
	}
	screen.icons[icon] = data
	return data
}

// build makes the items in the order of flatten. A separator is nil.
func (screen *Screen) build(items []tray.Item, parent *systray.MenuItem) {
	for _, item := range items {
		if item.Title == "" {
			separate(parent)
			screen.items = append(screen.items, nil)
			continue
		}
		made := add(parent, item)
		screen.items = append(screen.items, made)
		if len(item.Items) > 0 {
			screen.build(item.Items, made)
			continue
		}
		go screen.listen(made, item.Action)
	}
}

func (screen *Screen) listen(item *systray.MenuItem, action tray.Action) {
	for range item.ClickedCh {
		go screen.Clicked(action)
	}
}

func separate(parent *systray.MenuItem) {
	if parent == nil {
		systray.AddSeparator()
		return
	}
	parent.AddSeparator()
}

func add(parent *systray.MenuItem, item tray.Item) *systray.MenuItem {
	title := label(item.Title)
	switch {
	case parent == nil && item.Checkbox:
		return systray.AddMenuItemCheckbox(title, "", item.Checked)
	case parent == nil:
		return systray.AddMenuItem(title, "")
	case item.Checkbox:
		return parent.AddSubMenuItemCheckbox(title, "", item.Checked)
	}
	return parent.AddSubMenuItem(title, "")
}

func apply(made *systray.MenuItem, item tray.Item) {
	made.SetTitle(label(item.Title))
	if item.Disabled {
		made.Disable()
	} else {
		made.Enable()
	}
	if item.Checked {
		made.Check()
	} else {
		made.Uncheck()
	}
	if item.Hidden {
		made.Hide()
	} else {
		made.Show()
	}
}

// label escapes the character that marks a keyboard shortcut.
func label(title string) string {
	switch runtime.GOOS {
	case "linux":
		return strings.ReplaceAll(title, "_", "__")
	case "windows":
		return strings.ReplaceAll(title, "&", "&&")
	}
	return title
}

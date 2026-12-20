// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package traymenu

import (
	"testing"

	"github.com/403-html/keerelay/core/tray"
)

func TestFlatten(t *testing.T) {
	flat := flatten([]tray.Item{{Title: "a", Items: []tray.Item{{Title: "b"}, {}}}, {Title: "c"}})
	text := ""
	for _, item := range flat {
		text += item.Title + ","
	}
	if text != "a,b,,c," {
		t.Errorf("order %q", text)
	}
}

func TestSame(t *testing.T) {
	item := tray.Item{Title: "a"}
	for _, other := range []tray.Item{
		{Title: "b"}, {Title: "a", Hidden: true}, {Title: "a", Disabled: true}, {Title: "a", Checked: true},
	} {
		if same(item, other) {
			t.Errorf("%+v is not the same", other)
		}
	}
	if !same(item, item) {
		t.Error("an item is the same as itself")
	}
}

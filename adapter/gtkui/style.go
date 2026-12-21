// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package gtkui

import (
	"codeberg.org/puregotk/puregotk/v4/gdk"
	"codeberg.org/puregotk/puregotk/v4/gtk"
)

// pageIcon is the style class of the large icon of a short page.
const pageIcon = "page-icon"

// style makes the labels and icons in the rows easier to read. The theme
// dims them to 55% and the indicator to 30%, which is faint on a row.
const style = `
row label.subtitle, row.entry .subtitle, .dim-label,
row.entry > box.header > .editable-area > .indicator,
row.entry > box.header > .editable-area > .edit-icon,
image.page-icon { opacity: 0.8; }
@media (prefers-contrast: more) {
  row label.subtitle, row.entry .subtitle, .dim-label,
  row.entry > box.header > .editable-area > .indicator,
  row.entry > box.header > .editable-area > .edit-icon,
  image.page-icon { opacity: 1; }
}
`

// loadStyle adds the style for all windows, over the theme.
func loadStyle() {
	provider := gtk.NewCssProvider()
	provider.LoadFromString(style)
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), provider,
		uint32(gtk.STYLE_PROVIDER_PRIORITY_APPLICATION))
}

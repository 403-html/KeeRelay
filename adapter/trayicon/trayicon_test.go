// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package trayicon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"

	"github.com/403-html/keerelay/core/tray"
)

var icons = []tray.Icon{
	tray.IconSynced, tray.IconSyncing, tray.IconWaiting, tray.IconOffline, tray.IconPaused,
	tray.IconStopped, tray.IconLocked, tray.IconConflict, tray.IconError,
}

// glyph returns the white pixels of an icon, without the color of the tile.
func glyph(icon tray.Icon) string {
	image, text := Image(icon), ""
	for i := range Size * Size {
		pixel := image.NRGBAAt(i%Size, i/Size)
		if min(pixel.R, pixel.G, pixel.B) > 0xF0 && pixel.A == opaque {
			text += "#"
			continue
		}
		text += " "
	}
	return text
}

func TestIconsDiffer(t *testing.T) {
	seen := map[string]tray.Icon{}
	for _, icon := range icons {
		text := glyph(icon)
		if other, ok := seen[text]; ok {
			t.Errorf("%s looks like %s", icon, other)
		}
		seen[text] = icon
		if Image(icon).NRGBAAt(0, 0).A != 0 {
			t.Errorf("%s has no round corner", icon)
		}
	}
}

func TestFormats(t *testing.T) {
	for _, icon := range icons {
		data, err := PNG(icon)
		if err != nil {
			t.Fatal(err)
		}
		image, err := png.Decode(bytes.NewReader(data))
		if err != nil || image.Bounds().Dx() != Size {
			t.Errorf("%s: %v", icon, err)
		}
		data, err = ICO(icon)
		if err != nil {
			t.Fatal(err)
		}
		// The entry has the size and the place of the image.
		size, start := binary.LittleEndian.Uint32(data[14:]), binary.LittleEndian.Uint32(data[18:])
		if int(size+start) != len(data) || binary.LittleEndian.Uint32(data[start:]) != headerSize {
			t.Errorf("%s: %d bytes, the image has %d bytes from %d", icon, len(data), size, start)
		}
	}
}

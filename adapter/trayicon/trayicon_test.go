// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package trayicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"testing"

	"github.com/403-html/keerelay/core/tray"
)

var icons = []tray.Icon{
	tray.IconSynced, tray.IconSyncing, tray.IconWaiting, tray.IconOffline, tray.IconPaused,
	tray.IconStopped, tray.IconLocked, tray.IconConflict, tray.IconError,
}

// same lists the icons that look the same on purpose. The menu tells the
// difference.
var same = map[tray.Icon]tray.Icon{tray.IconWaiting: tray.IconSyncing, tray.IconConflict: tray.IconLocked}

func TestIconsDiffer(t *testing.T) {
	seen := map[string]tray.Icon{}
	for _, icon := range icons {
		text := string(Image(icon, Dark).Pix)
		if other, ok := seen[text]; ok && same[icon] != other {
			t.Errorf("%s looks like %s", icon, other)
		}
		seen[text] = icon
		if Image(icon, Dark).NRGBAAt(0, 0).A != 0 {
			t.Errorf("%s fills the corner", icon)
		}
	}
}

// TestColorOnlyToAct keeps the icon in the color of the panel, except
// when the user must do something.
func TestColorOnlyToAct(t *testing.T) {
	act := map[tray.Icon]bool{tray.IconStopped: true, tray.IconLocked: true, tray.IconConflict: true, tray.IconError: true}
	for _, panel := range []Panel{Dark, Light, Template} {
		for _, icon := range icons {
			colored, inked := colors(Image(icon, panel), inks[panel])
			if colored != act[icon] || !inked {
				t.Errorf("panel %d, %s: colored %t, has the mark %t", panel, icon, colored, inked)
			}
		}
	}
}

func TestFormats(t *testing.T) {
	for _, icon := range icons {
		data, err := PNG(icon, Dark)
		if err != nil {
			t.Fatal(err)
		}
		image, err := png.Decode(bytes.NewReader(data))
		if err != nil || image.Bounds().Dx() != Size {
			t.Errorf("%s: %v", icon, err)
		}
		data, err = ICO(icon, Dark)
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

// colors reports if a visible pixel has another color than the ink, and
// if one has the ink.
func colors(image *image.NRGBA, ink paint) (colored, inked bool) {
	const channels = 4
	for i := 0; i < len(image.Pix); i += channels {
		if image.Pix[i+channels-1] == 0 {
			continue
		}
		pixel := paint{image.Pix[i], image.Pix[i+1], image.Pix[i+2]}
		colored = colored || pixel != ink
		inked = inked || pixel == ink
	}
	return colored, inked
}

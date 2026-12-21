// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package trayicon draws the icons of the tray. Each icon is the KeeRelay
// mark in one color for the panel. Only a state that needs the user has a
// colored badge.
package trayicon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/403-html/keerelay/core/tray"
)

// Panel tells the colors of the panel behind the icon.
type Panel int

// Panels. The system colors a Template icon itself, for example on macOS.
const (
	Dark Panel = iota
	Light
	Template
)

// Size of an icon and of its parts, in pixels.
const (
	Size   = 64
	opaque = 0xFF
	// dim is the opacity of the mark when nothing syncs.
	dim = 0.5
	// samples is the number of samples on each side of a pixel.
	samples = 4
)

// paint is a color without transparency: red, green and blue.
type paint struct{ red, green, blue uint8 }

// Colors of the mark for each panel, and of the badges.
var (
	inks  = map[Panel]paint{Dark: {0xFF, 0xFF, 0xFF}, Light: {0x24, 0x24, 0x24}, Template: {0, 0, 0}}
	amber = paint{0xF5, 0xB0, 0x1E}
	red   = paint{0xE0, 0x1B, 0x24}
	black = paint{0x1E, 0x1E, 0x1E}
	white = paint{0xFF, 0xFF, 0xFF}
)

// look is how an icon differs from the plain mark.
type look struct {
	faded bool
	badge *badge
}

// badge is a circle with a glyph. A badge without a fill has the color of
// the mark, and its glyph is a hole.
type badge struct {
	fill, ink *paint
	glyph     []line
}

var (
	syncBadge  = &badge{glyph: []line{{{42, 49}}, {{49, 49}}, {{56, 49}}}}
	pauseBadge = &badge{glyph: []line{{{45.5, 44}, {45.5, 54}}, {{52.5, 44}, {52.5, 54}}}}
	alertBadge = &badge{fill: &amber, ink: &black, glyph: []line{{{49, 42}, {49, 50}}, {{49, 56}}}}
	errorBadge = &badge{fill: &red, ink: &white, glyph: []line{{{44, 44}, {54, 54}}, {{54, 44}, {44, 54}}}}
)

var looks = map[tray.Icon]look{
	tray.IconSynced:   {},
	tray.IconSyncing:  {badge: syncBadge},
	tray.IconWaiting:  {badge: syncBadge},
	tray.IconOffline:  {faded: true},
	tray.IconPaused:   {faded: true, badge: pauseBadge},
	tray.IconStopped:  {faded: true, badge: alertBadge},
	tray.IconLocked:   {badge: alertBadge},
	tray.IconConflict: {badge: alertBadge},
	tray.IconError:    {badge: errorBadge},
}

// Colored reports if the icon has a colored badge. A Template icon loses
// its colors, so it is not good for these icons.
func Colored(icon tray.Icon) bool {
	badge := looks[icon].badge
	return badge != nil && badge.fill != nil
}

// Image draws an icon for the panel.
func Image(icon tray.Icon, panel Panel) *image.NRGBA {
	look, ink := looks[icon], inks[panel]
	out := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	for row := range Size {
		for column := range Size {
			out.SetNRGBA(column, row, pixel(look, ink, column, row))
		}
	}
	return out
}

func pixel(look look, ink paint, column, row int) color.NRGBA {
	mark, disc, gap := 0.0, 0.0, 0.0
	for i := range samples * samples {
		spot := point{float64(column) + (float64(i%samples)+half)/samples, float64(row) + (float64(i/samples)+half)/samples}
		mark += inside(markSpot(spot), markShapes)
		if look.badge != nil {
			disc += inside(spot, badgeDisc)
			gap += inside(spot, badgeGap)
		}
	}
	const count = samples * samples
	mark, disc, gap = mark/count, disc/count, gap/count
	alpha := mark * (1 - gap)
	if look.faded {
		alpha *= dim
	}
	if look.badge == nil || disc == 0 {
		return shade(ink, alpha)
	}
	glyph := cover(glyphDistance(point{float64(column) + half, float64(row) + half}, look.badge.glyph) - stroke)
	if look.badge.fill == nil {
		return shade(ink, alpha+disc*(1-glyph))
	}
	return blend(*look.badge.fill, *look.badge.ink, glyph, alpha, disc, ink)
}

// shade is the ink with an opacity.
func shade(ink paint, alpha float64) color.NRGBA {
	return color.NRGBA{R: ink.red, G: ink.green, B: ink.blue, A: level(min(1, alpha))}
}

// blend puts a colored badge over the mark. They do not touch, so one of
// them gives the color.
func blend(fill, glyphInk paint, glyph, mark, disc float64, ink paint) color.NRGBA {
	mix := func(from, until uint8) uint8 {
		return level((float64(from) + (float64(until)-float64(from))*glyph) / opaque)
	}
	if mark > disc {
		return shade(ink, mark)
	}
	return color.NRGBA{
		R: mix(fill.red, glyphInk.red), G: mix(fill.green, glyphInk.green), B: mix(fill.blue, glyphInk.blue),
		A: level(min(1, disc+mark)),
	}
}

func level(part float64) uint8 { return uint8(math.Round(part * opaque)) }

// cover is how much of a pixel is inside a shape, for smooth edges.
func cover(distance float64) float64 { return min(1, max(0, half-distance)) }

// PNG returns the icon for Linux and macOS.
func PNG(icon tray.Icon, panel Panel) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, Image(icon, panel))
	return out.Bytes(), err
}

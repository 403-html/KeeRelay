// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package trayicon draws the icons of the tray. Each icon is a colored
// tile with one white glyph, so it is clear at 16 pixels and on each panel.
package trayicon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/403-html/keerelay/core/tray"
)

// Size of an icon and of its parts, in pixels.
const (
	Size       = 64
	half       = Size / 2.0
	tileRadius = 14.0
	tileMargin = 2.0
	stroke     = 4.5
	opaque     = 0xFF
)

// paint is a color without transparency: red, green and blue.
type paint struct{ red, green, blue uint8 }

// Colors of the tiles. The glyphs also differ, so nobody needs the color.
var (
	blue  = paint{0x23, 0x48, 0xDC}
	gray  = paint{0x6B, 0x72, 0x80}
	amber = paint{0xB4, 0x53, 0x09}
	red   = paint{0xC8, 0x1E, 0x1E}
)

type point struct{ left, top float64 }

// line is a stroke through its points. A single point is a dot.
type line []point

// drawing is a tile with a glyph.
type drawing struct {
	tile  paint
	glyph []line
}

var drawings = map[tray.Icon]drawing{
	tray.IconSynced:   {blue, []line{{{18, 33}, {28, 43}, {47, 22}}}},
	tray.IconSyncing:  {blue, syncGlyph()},
	tray.IconWaiting:  {blue, []line{{{18, 32}}, {{32, 32}}, {{46, 32}}}},
	tray.IconOffline:  {gray, []line{{{18, 32}, {46, 32}}}},
	tray.IconPaused:   {gray, []line{{{24, 20}, {24, 44}}, {{40, 20}, {40, 44}}}},
	tray.IconStopped:  {gray, []line{{{22, 22}, {42, 22}, {42, 42}, {22, 42}, {22, 22}}}},
	tray.IconLocked:   {amber, lockGlyph()},
	tray.IconConflict: {amber, []line{{{32, 15}, {32, 36}}, {{32, 48}}}},
	tray.IconError:    {red, []line{{{21, 21}, {43, 43}}, {{43, 21}, {21, 43}}}},
}

// Angles and sizes of the arcs, clockwise from the right side.
const (
	arcRadius    = 14.5
	arcPoints    = 16
	shackle      = 8.0
	arcStart     = 0
	arcEnd       = math.Pi * 1.5
	shackleTop   = 26.0
	shackleStart = math.Pi
)

// syncGlyph is an open circle with an arrow head.
func syncGlyph() []line {
	return []line{arc(point{half, half}, arcRadius, arcStart, arcEnd), {{34, 11}, {41, 18}, {34, 25}, {34, 11}}}
}

func lockGlyph() []line {
	body := line{{20, 31}, {44, 31}, {44, 46}, {20, 46}, {20, 31}, {44, 46}, {44, 31}, {20, 46}}
	return []line{body, {{20, 38}, {44, 38}}, arc(point{half, shackleTop}, shackle, shackleStart, shackleStart+math.Pi)}
}

func arc(center point, radius, from, until float64) line {
	var spots line
	for i := range arcPoints + 1 {
		angle := from + (until-from)*float64(i)/arcPoints
		spots = append(spots, point{center.left + radius*math.Cos(angle), center.top + radius*math.Sin(angle)})
	}
	return spots
}

// Image draws an icon.
func Image(icon tray.Icon) *image.NRGBA {
	drawing := drawings[icon]
	out := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	for row := range Size {
		for column := range Size {
			const center = 0.5
			spot := point{float64(column) + center, float64(row) + center}
			tile := cover(tileDistance(spot))
			white := cover(glyphDistance(spot, drawing.glyph) - stroke)
			out.SetNRGBA(column, row, blend(drawing.tile, white, tile))
		}
	}
	return out
}

// cover is how much of a pixel is inside a shape, for smooth edges.
func cover(distance float64) float64 {
	const edge = 0.5
	return min(1, max(0, edge-distance))
}

func blend(tile paint, white, alpha float64) color.NRGBA {
	mix := func(value uint8) uint8 { return uint8(math.Round(float64(value) + (opaque-float64(value))*white)) }
	return color.NRGBA{R: mix(tile.red), G: mix(tile.green), B: mix(tile.blue), A: uint8(math.Round(alpha * opaque))}
}

// tileDistance is the distance to a square with round corners. It is
// negative inside the square.
func tileDistance(spot point) float64 {
	const inner = half - tileMargin - tileRadius
	left := math.Abs(spot.left-half) - inner
	top := math.Abs(spot.top-half) - inner
	return math.Hypot(max(left, 0), max(top, 0)) + min(max(left, top), 0) - tileRadius
}

func glyphDistance(spot point, glyph []line) float64 {
	nearest := math.Inf(1)
	for _, line := range glyph {
		for i := range line {
			nearest = min(nearest, segmentDistance(spot, line[max(0, i-1)], line[i]))
		}
	}
	return nearest
}

// segmentDistance is the distance to the line between two points.
func segmentDistance(spot, from, until point) float64 {
	width, height := until.left-from.left, until.top-from.top
	along := 0.0
	if length := width*width + height*height; length > 0 {
		along = ((spot.left-from.left)*width + (spot.top-from.top)*height) / length
	}
	along = min(1, max(0, along))
	return math.Hypot(spot.left-from.left-along*width, spot.top-from.top-along*height)
}

// PNG returns the icon for Linux and macOS.
func PNG(icon tray.Icon) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, Image(icon))
	return out.Bytes(), err
}

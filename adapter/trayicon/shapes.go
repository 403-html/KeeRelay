// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package trayicon

import "math"

// Sizes of the shapes, in pixels of an icon. The mark comes from
// docs/assets/keerelay-mark.svg.
const (
	half = 0.5
	// outline is half of the stroke around each shape of the mark.
	outline = 0.5
	// stroke is half of the width of a glyph line in a badge.
	stroke      = 2.0
	ringInner   = 8.7
	ringOuter   = 13.3
	badgeRadius = 14.5
	// badgeSpace is the empty ring between the badge and the mark.
	badgeSpace = 3.0
	degree     = math.Pi / 180
	turn       = 2 * math.Pi
	// markScale makes the mark of the SVG fill the icon.
	markScale = 1.25
)

type point struct{ left, top float64 }

// line is a stroke through its points. A single point is a dot.
type line []point

// shape is a part of a drawing.
type shape interface{ contains(spot point) bool }

// sector is a part of a ring. The angles go clockwise from the right side.
type sector struct {
	center        point
	inner, outer  float64
	from, through float64
}

func (part sector) contains(spot point) bool {
	left, top := spot.left-part.center.left, spot.top-part.center.top
	radius := math.Hypot(left, top)
	if radius < part.inner-outline || radius > part.outer+outline {
		return false
	}
	grow := outline / radius
	angle := math.Mod(math.Atan2(top, left)-part.from+grow+turn, turn)
	return angle <= part.through-part.from+2*grow
}

// polygon is a convex shape with its corners in order.
type polygon []point

func (corners polygon) contains(spot point) bool {
	inside := true
	for i := range corners {
		from, until := corners[i], corners[(i+1)%len(corners)]
		side := (until.left-from.left)*(spot.top-from.top) - (until.top-from.top)*(spot.left-from.left)
		inside = inside && side >= 0
	}
	if inside {
		return true
	}
	return corners.near(spot)
}

// near reports if the spot is on the outline.
func (corners polygon) near(spot point) bool {
	for i := range corners {
		if segmentDistance(spot, corners[i], corners[(i+1)%len(corners)]) <= outline {
			return true
		}
	}
	return false
}

// circle is a disc.
type circle struct {
	center point
	radius float64
}

func (disc circle) contains(spot point) bool {
	return math.Hypot(spot.left-disc.center.left, spot.top-disc.center.top) <= disc.radius
}

var (
	ringCenter = point{25.11, 23.44}
	markShapes = []shape{
		sector{ringCenter, ringInner, ringOuter, -37 * degree, 94 * degree},
		polygon{{24.64, 30.12}, {24.04, 38.7}, {19.28, 32.77}},
		sector{ringCenter, ringInner, ringOuter, 143 * degree, 274 * degree},
		polygon{{25.58, 16.75}, {26.18, 8.18}, {30.94, 14.11}},
		polygon{{33.31, 28.39}, {52.19, 47.27}, {48.94, 50.52}, {30.06, 31.64}},
		polygon{{45.62, 47.19}, {48.94, 50.51}, {43.63, 55.82}, {40.31, 52.5}},
		polygon{{40.18, 41.75}, {43.22, 44.79}, {39.89, 48.12}, {36.85, 45.08}},
	}
	// markMiddle is the middle of the mark in the SVG.
	markMiddle  = point{33.35, 32}
	badgeCenter = point{49, 49}
	badgeDisc   = []shape{circle{badgeCenter, badgeRadius}}
	badgeGap    = []shape{circle{badgeCenter, badgeRadius + badgeSpace}}
)

// inside is 1 if one of the shapes has the spot, or else 0.
func inside(spot point, shapes []shape) float64 {
	for _, part := range shapes {
		if part.contains(spot) {
			return 1
		}
	}
	return 0
}

// markSpot returns the spot of the icon in the coordinates of the SVG.
func markSpot(spot point) point {
	const middle = Size / 2.0
	return point{
		(spot.left-middle)/markScale + markMiddle.left,
		(spot.top-middle)/markScale + markMiddle.top,
	}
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

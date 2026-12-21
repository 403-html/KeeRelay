// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package trayicon

import (
	"bytes"
	"encoding/binary"

	"github.com/403-html/keerelay/core/tray"
)

// Values of the ICO format.
const (
	typeIcon    = 1
	fileHeader  = 6
	entrySize   = 16
	headerSize  = 40
	bitsInPixel = 32
	byteBits    = 8
	// maskRow is one row of the 1-bit mask. A row has full 4 byte words.
	maskRow = Size / byteBits
)

// ICO returns the icon for Windows. It has one image without compression,
// because not all parts of Windows read a small PNG in an ICO file.
func ICO(icon tray.Icon, panel Panel) ([]byte, error) {
	const pixels = Size * Size * bitsInPixel / byteBits
	var out bytes.Buffer
	parts := []any{
		// The file header, then the entry of the image.
		uint16(0), uint16(typeIcon), uint16(1),
		uint8(Size), uint8(Size), uint8(0), uint8(0), uint16(1), uint16(bitsInPixel),
		uint32(headerSize + pixels + maskRow*Size), uint32(fileHeader + entrySize),
		// The bitmap header. The height counts the image and the mask.
		uint32(headerSize), int32(Size), int32(Size + Size), uint16(1), uint16(bitsInPixel),
		uint32(0), uint32(pixels), int32(0), int32(0), uint32(0), uint32(0),
	}
	for _, part := range parts {
		if err := binary.Write(&out, binary.LittleEndian, part); err != nil {
			return nil, err
		}
	}
	image := Image(icon, panel)
	for i := range Size {
		for column := range Size {
			// The last row comes first.
			pixel := image.NRGBAAt(column, Size-1-i)
			out.Write([]byte{pixel.B, pixel.G, pixel.R, pixel.A})
		}
	}
	// The mask is empty, because the pixels have an alpha value.
	out.Write(make([]byte, maskRow*Size))
	return out.Bytes(), nil
}

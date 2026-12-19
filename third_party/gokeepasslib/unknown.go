package gokeepasslib

// KeeRelay patch: keep XML elements that this library does not model.
// See ../PATCHES.md.

import (
	"encoding/xml"
	"errors"
	"strings"
)

// ErrProtectedUnknownElement is returned when an unknown element holds a
// value that is protected with the inner random stream. The library cannot
// keep the stream in order for such a value, so it refuses to decode it.
var ErrProtectedUnknownElement = errors.New("unknown element contains a protected value")

// UnknownElement is an XML element that the library does not model.
// It is kept verbatim and written back when the database is encoded.
type UnknownElement struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	InnerXML string     `xml:",innerxml"`
}

func decodeUnknownElement(d *xml.Decoder, start xml.StartElement) (UnknownElement, error) {
	var u UnknownElement
	if err := d.DecodeElement(&u, &start); err != nil {
		return u, err
	}
	if u.hasProtectedValue() {
		return u, ErrProtectedUnknownElement
	}
	return u, nil
}

func (u UnknownElement) hasProtectedValue() bool {
	for _, a := range u.Attrs {
		if a.Name.Local == "Protected" && strings.EqualFold(a.Value, "true") {
			return true
		}
	}
	inner := strings.ToLower(u.InnerXML)
	return strings.Contains(inner, `protected="true"`) || strings.Contains(inner, `protected='true'`)
}

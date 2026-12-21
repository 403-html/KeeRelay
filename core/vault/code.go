// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Code lets one new device register. Only the owner of the server makes it.
type Code struct {
	// Text has the form 123-456.
	Text    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// ErrNotACode is for a text that is not a code, for example a token.
var ErrNotACode = errors.New("this is not a code. A code has 6 digits, for example 123-456")

// CodeDigits is the number of digits in a code.
const CodeDigits = 6

// codeHalf is the number of digits before the hyphen. A text of more
// than maxCodeText letters is never a code, so a token is never a code.
const (
	codeHalf    = CodeDigits / 2
	maxCodeText = 16
)

// ParseCode returns the digits of a code. A user can type it with spaces,
// any dash and full-width digits.
func ParseCode(text string) (string, bool) {
	var digits strings.Builder
	for _, char := range text {
		switch {
		case char >= '0' && char <= '9':
			digits.WriteRune(char)
		case char >= '０' && char <= '９':
			digits.WriteRune('0' + char - '０')
		case !unicode.IsSpace(char) && !unicode.Is(unicode.Pd, char) && char != '−':
			return "", false
		}
	}
	return digits.String(), utf8.RuneCountInString(text) <= maxCodeText && digits.Len() == CodeDigits
}

// FormatCode makes the digits of a code easy to read.
func FormatCode(digits string) string { return digits[:codeHalf] + "-" + digits[codeHalf:] }

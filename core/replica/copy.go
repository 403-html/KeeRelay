// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"slices"
	"strconv"
	"strings"
)

// MaxCopies is the largest number of copies on one computer, with the main
// copy. Each copy is a database with its own registration.
const MaxCopies = 8

// maxCopyName is the longest name of a copy. The name of a new copy keeps
// room for a number.
const (
	maxCopyName  = 32
	baseCopyName = 24
	// firstNumber is the number of the second copy with the same name.
	firstNumber = 2
)

// ValidCopy reports if a name can be the folder of a copy. It has 1 to 32
// lowercase letters, digits and hyphens, and starts with a letter or digit.
func ValidCopy(name string) bool {
	if name == "" || len(name) > maxCopyName || name[0] == '-' {
		return false
	}
	return strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// CopyName makes a free name for a new copy from the folder of its
// database, for example "usb" for /media/usb/vault.kdbx.
func CopyName(path string, taken []string) string {
	parts := strings.FieldsFunc(path, func(char rune) bool { return char == '/' || char == '\\' })
	base := ""
	if len(parts) > 1 {
		base = clean(parts[len(parts)-2])
	}
	if base == "" {
		base = "copy"
	}
	name := base
	for i := range MaxCopies + 1 {
		if !slices.Contains(taken, name) {
			return name
		}
		name = base + "-" + strconv.Itoa(i+firstNumber)
	}
	return name
}

// clean keeps the letters and digits and puts a hyphen between groups.
func clean(text string) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(char rune) bool {
		return (char < 'a' || char > 'z') && (char < '0' || char > '9')
	})
	name := strings.Join(fields, "-")
	return strings.TrimRight(name[:min(len(name), baseCopyName)], "-")
}

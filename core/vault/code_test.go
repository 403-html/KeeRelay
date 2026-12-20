// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import "testing"

func TestParseCode(t *testing.T) {
	for text, want := range map[string]bool{
		"123456": true, "123-456": true, " 123 456 ": true, "000-000": true, "12345": false, "1234567": false,
		"12345x": false, "": false, "١٢٣٤٥٦": false, "123456\n123456": false,
		"123–456": true, "１２３４５６": true, "123−456": true, "123\u00a0456": true, "12345６": true,
		"----------123456": true, "-----------123456": false, "/123456": false, ":123456": false,
	} {
		digits, ok := ParseCode(text)
		if ok != want || ok && len(digits) != CodeDigits {
			t.Errorf("ParseCode(%q) = %q, %t", text, digits, ok)
		}
	}
	if digits, _ := ParseCode("９０-０9"); digits != "9009" {
		t.Errorf("ParseCode() = %q", digits)
	}
	if got := FormatCode("012345"); got != "012-345" {
		t.Errorf("FormatCode() = %q", got)
	}
}

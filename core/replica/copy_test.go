// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica_test

import (
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/replica"
)

func TestValidCopy(t *testing.T) {
	for name, want := range map[string]bool{
		"usb": true, "a": true, "travel-usb-2": true, "9": true, strings.Repeat("a", 32): true,
		"": false, "-usb": false, "USB": false, "a b": false, "../x": false, "a.b": false,
		strings.Repeat("a", 33): false, "ż": false,
	} {
		if got := replica.ValidCopy(name); got != want {
			t.Errorf("ValidCopy(%q) = %v", name, got)
		}
	}
}

func TestCopyName(t *testing.T) {
	long := strings.Repeat("ab", 12) + "-cd"
	for _, test := range []struct {
		path  string
		taken []string
		want  string
	}{
		{"/media/ink/My USB/vault.kdbx", nil, "my-usb"},
		{`D:\Travel\vault.kdbx`, []string{"travel"}, "travel-2"},
		{"/media/usb/vault.kdbx", []string{"usb", "usb-2"}, "usb-3"},
		{"vault.kdbx", nil, "copy"},
		{"/ż/vault.kdbx", nil, "copy"},
		{"/" + long + "/vault.kdbx", nil, strings.Repeat("ab", 12)},
		{"/" + strings.Repeat("a", 23) + "-b/v.kdbx", nil, strings.Repeat("a", 23)},
		{"/AZ09 az/v.kdbx", nil, "az09-az"},
		{"/usb/v.kdbx", []string{"usb", "usb-2", "usb-3", "usb-4", "usb-5", "usb-6", "usb-7", "usb-8"}, "usb-9"},
	} {
		got := replica.CopyName(test.path, test.taken)
		if got != test.want || !replica.ValidCopy(got) {
			t.Errorf("CopyName(%q, %v) = %q, want %q", test.path, test.taken, got, test.want)
		}
	}
	var taken []string
	for range replica.MaxCopies + 2 {
		taken = append(taken, replica.CopyName("/usb/v.kdbx", taken))
	}
	if !replica.ValidCopy(taken[len(taken)-1]) {
		t.Errorf("names %v", taken)
	}
}

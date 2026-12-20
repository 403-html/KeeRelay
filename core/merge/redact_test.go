// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"strings"
	"testing"
	"time"

	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

func TestRedacted(t *testing.T) {
	before := Comparison{Fields: []FieldPair{{
		Name:  "Password",
		Local: Value{Exists: true, Secret: true, Text: "secret"}, Remote: Value{Exists: true, Text: "żółw"},
	}, {Name: "URL", Local: Value{Exists: true, Text: "żółwie"}}}}
	after := before.Redacted(4)
	if got := after.Fields[0]; got.Local != (Value{Exists: true, Secret: true}) || got.Remote.Text != "żółw" {
		t.Errorf("fields %+v", got)
	}
	if got := after.Fields[1].Local.Text; !strings.HasPrefix(got, "żółw...") {
		t.Errorf("a long value is %q", got)
	}
	if before.Fields[0].Local.Text != "secret" {
		t.Error("Redacted changed the original")
	}
}

func TestRedactedNames(t *testing.T) {
	names := Comparison{
		Local: Version{Name: "żółwie", Group: "żółwie"}, Remote: Version{Name: "żółw", Group: "żółw"},
		Fields: []FieldPair{{Name: "żółwie"}},
	}
	got := names.Redacted(4)
	if got.Local.Name != "żółw..." || got.Local.Group != "żółw..." || got.Fields[0].Name != "żółw..." ||
		got.Remote != names.Remote {
		t.Errorf("names %+v", got)
	}
	for _, protect := range []*bool{&names.Local.SecretName, &names.Remote.SecretName} {
		*protect = true
		if got := names.Redacted(4); got.Local.Name+got.Remote.Name != "" || !got.Local.SecretName || !got.Remote.SecretName {
			t.Errorf("a protected title leaks: %+v", got)
		}
		*protect = false
	}
}

func TestDatesFitIntoJSON(t *testing.T) {
	if !dateOf(nil).IsZero() {
		t.Error("no date is a date")
	}
	for year, want := range map[int]bool{-1: false, 0: true, 2026: true, maxYear: true, maxYear + 1: false} {
		date := time.Date(year, 6, 1, 0, 0, 0, 0, time.UTC)
		if got := dateOf(&wrappers.TimeWrapper{Time: date}); got.Equal(date) != want {
			t.Errorf("year %d becomes %v", year, got)
		}
	}
}

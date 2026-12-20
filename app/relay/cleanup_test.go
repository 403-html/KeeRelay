// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"errors"
	"slices"
	"testing"
)

// fill uploads count revisions as the device.
func (fix *fixture) fill(t *testing.T, device string, count int) {
	t.Helper()
	for i := range count {
		pre := after(uint64(i))
		if i == 0 {
			pre = create()
		}
		fix.mustUpload(t, device, string(rune('a'+i)), pre)
	}
}

func numbers(fix *fixture) []uint64 {
	var got []uint64
	for _, rev := range fix.service.Revisions() {
		got = append(got, rev.Number)
	}
	return got
}

func TestCleanupKeepsMergeBases(t *testing.T) {
	fix := newFixture(t)
	phone, _ := fix.register(t, "phone")
	fix.fill(t, fix.writer, 4)
	if err := fix.service.SetBase(phone.DeviceID, 2); err != nil {
		t.Fatal(err)
	}
	deleted, err := fix.service.Cleanup()
	if err != nil || !slices.Equal(deleted, []uint64{1, 3}) {
		t.Fatalf("Cleanup() = %v, %v", deleted, err)
	}
	if !slices.Equal(numbers(fix), []uint64{2, 4}) || len(fix.revisions.meta) != 2 {
		t.Fatalf("revisions = %v", numbers(fix))
	}
}

func TestCleanupIgnoresRevokedDevices(t *testing.T) {
	fix := newFixture(t)
	phone, _ := fix.register(t, "phone")
	fix.fill(t, fix.writer, 3)
	if err := fix.service.SetBase(phone.DeviceID, 1); err != nil {
		t.Fatal(err)
	}
	if err := fix.service.Revoke(phone.DeviceID); err != nil {
		t.Fatal(err)
	}
	if deleted, _ := fix.service.Cleanup(); !slices.Equal(deleted, []uint64{1, 2}) {
		t.Fatalf("Cleanup() = %v", deleted)
	}
}

func TestCleanupWithoutProtection(t *testing.T) {
	fix := newFixture(t)
	phone, _ := fix.register(t, "phone")
	fix.fill(t, fix.writer, 2)
	if err := fix.service.SetBase(phone.DeviceID, 1); err != nil {
		t.Fatal(err)
	}
	fix.service.config.Retention.ProtectMergeBases = false
	if deleted, _ := fix.service.Cleanup(); !slices.Equal(deleted, []uint64{1}) {
		t.Fatalf("Cleanup() = %v", deleted)
	}
}

func TestCleanupDisabled(t *testing.T) {
	fix := newFixture(t)
	fix.fill(t, fix.writer, 3)
	fix.service.config.Retention.Enabled = false
	if deleted, err := fix.service.Cleanup(); deleted != nil || err != nil {
		t.Fatalf("Cleanup() = %v, %v", deleted, err)
	}
	if len(numbers(fix)) != 3 {
		t.Fatal("a disabled cleanup deleted revisions")
	}
}

func TestCleanupStopsAtAnError(t *testing.T) {
	fix := newFixture(t)
	fix.fill(t, fix.writer, 3)
	fix.revisions.failDelete = true
	deleted, err := fix.service.Cleanup()
	if !errors.Is(err, errBoom) || len(deleted) != 0 || len(numbers(fix)) != 3 {
		t.Fatalf("Cleanup() = %v, %v", deleted, err)
	}
}

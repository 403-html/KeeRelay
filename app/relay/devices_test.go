// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

func TestRegisterAndAuthenticate(t *testing.T) {
	fix := newFixture(t)
	device, token := fix.register(t, "  laptop ")
	if device.Name != "laptop" || len(device.DeviceID) != 2*idBytes || device.Created != fix.now {
		t.Fatalf("Register() = %+v", device)
	}
	if strings.Contains(device.TokenHash, token) || device.TokenHash == "" {
		t.Fatal("the device keeps the token, not its digest")
	}
	if got, err := fix.service.Authenticate(token); err != nil || got.DeviceID != device.DeviceID {
		t.Fatalf("Authenticate() = %+v, %v", got, err)
	}
	if _, err := fix.service.Authenticate("other"); !errors.Is(err, vault.ErrUnauthorized) {
		t.Fatalf("Authenticate(other) error = %v", err)
	}
	if len(fix.devices.list) != 2 {
		t.Fatalf("saved devices = %d", len(fix.devices.list))
	}
}

func TestRegisterRejects(t *testing.T) {
	fix := newFixture(t)
	for _, name := range []string{"", " ", "a\nb", "a\u200bb", "a\u202eb", strings.Repeat("x", maxNameLen+1)} {
		if _, _, err := fix.add(name); !errors.Is(err, vault.ErrBadRequest) {
			t.Errorf("Register(%q) error = %v", name, err)
		}
	}
	if _, _, err := fix.add(strings.Repeat("é", maxNameLen)); err != nil {
		t.Errorf("Register(64 letters) error = %v", err)
	}
	fix.devices.failSave = true
	if _, _, err := fix.add("x"); !errors.Is(err, errBoom) {
		t.Errorf("Register() error = %v", err)
	}
	if len(fix.service.Devices()) != 2 {
		t.Errorf("a failed save changed the devices")
	}
}

func TestRegisterNeedsRandom(t *testing.T) {
	fix := newFixture(t)
	code := fix.code(t)
	fix.service.config.Random = strings.NewReader("short")
	if _, _, err := fix.service.Pair(code, "x", "a"); err == nil {
		t.Fatal("Pair() without random data did not fail")
	}
	fix.service.config.Random = strings.NewReader(strings.Repeat("r", idBytes))
	if _, _, err := fix.service.Pair(code, "x", "a"); err == nil {
		t.Fatal("Pair() without random data for the token did not fail")
	}
}

func TestOthers(t *testing.T) {
	fix := newFixture(t)
	phone, _ := fix.register(t, "phone")
	fix.register(t, "tablet")
	if err := fix.service.Revoke(fix.writer); err != nil {
		t.Fatal(err)
	}
	if got := fix.service.Others(phone.DeviceID); got != 1 {
		t.Fatalf("Others() = %d, want 1", got)
	}
	if got := fix.service.Others("missing"); got != 2 {
		t.Fatalf("Others(missing) = %d, want 2", got)
	}
}

func TestRevoke(t *testing.T) {
	fix := newFixture(t)
	device, token := fix.register(t, "phone")
	if err := fix.service.Revoke(device.DeviceID); err != nil {
		t.Fatal(err)
	}
	revoked := fix.service.Devices()[1].Revoked
	if revoked == nil || !revoked.Equal(fix.now) {
		t.Fatalf("revoked = %v", revoked)
	}
	if _, err := fix.service.Authenticate(token); !errors.Is(err, vault.ErrUnauthorized) {
		t.Fatalf("Authenticate() after revoke error = %v", err)
	}
	fix.now = fix.now.Add(time.Hour)
	if err := fix.service.Revoke(device.DeviceID); err != nil {
		t.Fatal(err)
	}
	if !fix.service.Devices()[1].Revoked.Equal(*revoked) {
		t.Fatal("a second revoke changed the time")
	}
	if err := fix.service.Revoke("missing"); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Revoke(missing) error = %v", err)
	}
}

func TestSetBase(t *testing.T) {
	fix := newFixture(t)
	device, _ := fix.register(t, "phone")
	fix.mustUpload(t, fix.writer, "one", create())
	if err := fix.service.SetBase(device.DeviceID, 1); err != nil {
		t.Fatal(err)
	}
	if fix.service.Devices()[1].Base != 1 {
		t.Fatal("SetBase() did not save the base")
	}
	if err := fix.service.SetBase(device.DeviceID, 2); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("SetBase(2) error = %v", err)
	}
}

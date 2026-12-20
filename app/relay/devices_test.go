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

func TestAdmin(t *testing.T) {
	fix := newFixture(t)
	if err := fix.service.Admin(adminToken); err != nil {
		t.Fatalf("Admin() error = %v", err)
	}
	if err := fix.service.Admin("wrong"); !errors.Is(err, vault.ErrUnauthorized) {
		t.Fatalf("Admin(wrong) error = %v", err)
	}
	fix.service.config.AdminToken = ""
	if err := fix.service.Admin(""); !errors.Is(err, vault.ErrUnauthorized) {
		t.Fatalf("Admin() without a token error = %v", err)
	}
}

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
		if _, _, err := fix.service.Register(name); !errors.Is(err, vault.ErrBadRequest) {
			t.Errorf("Register(%q) error = %v", name, err)
		}
	}
	if _, _, err := fix.service.Register(strings.Repeat("é", maxNameLen)); err != nil {
		t.Errorf("Register(64 letters) error = %v", err)
	}
	fix.devices.failSave = true
	if _, _, err := fix.service.Register("x"); !errors.Is(err, errBoom) {
		t.Errorf("Register() error = %v", err)
	}
	if len(fix.service.Devices()) != 2 {
		t.Errorf("a failed save changed the devices")
	}
}

func TestRegisterNeedsRandom(t *testing.T) {
	fix := newFixture(t)
	fix.service.config.Random = strings.NewReader("short")
	if _, _, err := fix.service.Register("x"); err == nil {
		t.Fatal("Register() without random data did not fail")
	}
	fix.service.config.Random = strings.NewReader(strings.Repeat("r", idBytes))
	if _, _, err := fix.service.Register("x"); err == nil {
		t.Fatal("Register() without random data for the token did not fail")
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

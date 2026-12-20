// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tokenstore

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/403-html/keerelay/core/replica"
)

func TestStore(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	var store Store
	device := replica.Device{Server: "https://one", DeviceID: "a1"}
	if _, err := store.Get(device); !errors.Is(err, replica.ErrNoToken) {
		t.Fatalf("error %v without a token", err)
	}
	if err := store.Set(device, "token"); err != nil {
		t.Fatal(err)
	}
	if token, err := store.Get(device); err != nil || token != "token" {
		t.Fatalf("token %q, %v", token, err)
	}
	other := replica.Device{Server: "https://two", DeviceID: "a1"}
	if _, err := store.Get(other); !errors.Is(err, replica.ErrNoToken) {
		t.Fatalf("error %v for the same ID on another server", err)
	}
	if err := store.Delete(device); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(device); !errors.Is(err, replica.ErrNoToken) {
		t.Fatalf("error %v for a second delete", err)
	}
	broken := errors.New("no service")
	keyring.MockInitWithError(broken)
	if err := store.Set(device, "token"); !errors.Is(err, broken) {
		t.Fatalf("error %v without a credential store", err)
	}
}

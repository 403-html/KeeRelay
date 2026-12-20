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
	if _, err := store.Get("id"); !errors.Is(err, replica.ErrNoToken) {
		t.Fatalf("error %v without a token", err)
	}
	if err := store.Set("id", "token"); err != nil {
		t.Fatal(err)
	}
	if token, err := store.Get("id"); err != nil || token != "token" {
		t.Fatalf("token %q, %v", token, err)
	}
	if err := store.Delete("id"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("id"); !errors.Is(err, replica.ErrNoToken) {
		t.Fatalf("error %v for a second delete", err)
	}
	broken := errors.New("no service")
	keyring.MockInitWithError(broken)
	if err := store.Set("id", "token"); !errors.Is(err, broken) {
		t.Fatalf("error %v without a credential store", err)
	}
}

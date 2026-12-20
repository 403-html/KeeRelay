// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package tokenstore keeps device tokens in the credential store of the
// operating system: Secret Service, macOS Keychain or Windows
// Credential Manager.
package tokenstore

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"

	"github.com/403-html/keerelay/core/replica"
)

// service is the name of the KeeRelay items in the credential store.
const service = "keerelay"

// Store implements the client.Tokens port.
type Store struct{}

// Set stores the token of a device.
func (store Store) Set(deviceID, token string) error {
	return wrap(keyring.Set(service, deviceID, token))
}

// Get returns the token of a device, or replica.ErrNoToken.
func (store Store) Get(deviceID string) (string, error) {
	token, err := keyring.Get(service, deviceID)
	return token, wrap(err)
}

// Delete removes the token of a device.
func (store Store) Delete(deviceID string) error {
	return wrap(keyring.Delete(service, deviceID))
}

func wrap(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return replica.ErrNoToken
	}
	return fmt.Errorf("credential store: %w", err)
}

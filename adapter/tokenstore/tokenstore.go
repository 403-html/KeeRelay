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
func (store Store) Set(device replica.Device, token string) error {
	return wrap(keyring.Set(service, account(device), token))
}

// Get returns the token of a device, or replica.ErrNoToken.
func (store Store) Get(device replica.Device) (string, error) {
	token, err := keyring.Get(service, account(device))
	return token, wrap(err)
}

// Delete removes the token of a device.
func (store Store) Delete(device replica.Device) error {
	return wrap(keyring.Delete(service, account(device)))
}

// account names the item of a device. It has the server, because another
// server could send the same device ID.
func account(device replica.Device) string {
	return device.DeviceID + "@" + device.Server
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

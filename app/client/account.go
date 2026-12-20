// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Tokens is the port for the credential store of the operating system.
type Tokens interface {
	Set(deviceID, token string) error
	// Get returns replica.ErrNoToken if there is no token.
	Get(deviceID string) (string, error)
	Delete(deviceID string) error
}

// Devices is the port for the registration of this device.
type Devices interface {
	// LoadDevice returns replica.ErrNotConfigured if there is none.
	LoadDevice() (replica.Device, error)
	SaveDevice(device replica.Device) error
	DeleteDevice() error
}

// Registrar is the port for the device endpoints of a server.
type Registrar interface {
	// Register needs the admin token. It returns the device token.
	Register(ctx context.Context, adminToken, name string) (vault.Device, string, error)
	Revoke(ctx context.Context, adminToken, deviceID string) error
	// Self returns the device that the token belongs to.
	Self(ctx context.Context, token string) (vault.Device, error)
}

// Account registers this device and keeps its token.
type Account struct {
	Tokens  Tokens
	Devices Devices
	// Server is not necessary for Token and Forget.
	Server Registrar
}

// Token returns the device token for a server address. It never returns
// a token for another address.
func (account Account) Token(server string) (string, error) {
	device, err := account.Devices.LoadDevice()
	if err != nil {
		return "", err
	}
	if device.Server != server {
		return "", replica.ErrServerChanged
	}
	return account.Tokens.Get(device.DeviceID)
}

// Ready reports if the server accepts the stored token of this device.
func (account Account) Ready(ctx context.Context, server string) (bool, error) {
	token, err := account.Token(server)
	for _, missing := range []error{replica.ErrNotConfigured, replica.ErrServerChanged, replica.ErrNoToken} {
		if errors.Is(err, missing) {
			return false, nil
		}
	}
	if err != nil {
		return false, err
	}
	_, err = account.Server.Self(ctx, token)
	if errors.Is(err, vault.ErrUnauthorized) {
		return false, nil
	}
	return err == nil, err
}

// Enroll stores a device token. If the token is not a device token, it
// is the admin token, and Enroll registers a new device with it.
func (account Account) Enroll(ctx context.Context, server, name, token string) (replica.Device, error) {
	found, err := account.Server.Self(ctx, token)
	if err == nil {
		return account.save(server, found, token)
	}
	if !errors.Is(err, vault.ErrUnauthorized) {
		return replica.Device{}, err
	}
	found, deviceToken, err := account.Server.Register(ctx, token, name)
	if err != nil {
		return replica.Device{}, err
	}
	device, err := account.save(server, found, deviceToken)
	if err != nil {
		// Nobody has the token now, so the device must not stay active.
		err = errors.Join(err, account.Server.Revoke(ctx, token, found.DeviceID))
	}
	return device, err
}

// Forget deletes the device token and the registration. The device stays
// active on the server until an admin revokes it.
func (account Account) Forget() (replica.Device, error) {
	device, err := account.Devices.LoadDevice()
	if err != nil {
		return device, err
	}
	if err := account.forget(device.DeviceID); err != nil {
		return device, err
	}
	return device, account.Devices.DeleteDevice()
}

// save stores the token first, so a registration always has a token. It
// then deletes the token of the old registration.
func (account Account) save(server string, found vault.Device, token string) (replica.Device, error) {
	device := replica.Device{Server: server, DeviceID: found.DeviceID, Name: found.Name}
	old, err := account.Devices.LoadDevice()
	if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
		return device, err
	}
	if err := account.Tokens.Set(device.DeviceID, token); err != nil {
		return device, err
	}
	if err := account.Devices.SaveDevice(device); err != nil {
		return device, err
	}
	if old.DeviceID == "" || old.DeviceID == device.DeviceID {
		return device, nil
	}
	return device, account.forget(old.DeviceID)
}

func (account Account) forget(deviceID string) error {
	err := account.Tokens.Delete(deviceID)
	if errors.Is(err, replica.ErrNoToken) {
		return nil
	}
	return err
}

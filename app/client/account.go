// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Tokens is the port for the credential store of the operating system.
// A token belongs to one device on one server.
type Tokens interface {
	Set(device replica.Device, token string) error
	// Get returns replica.ErrNoToken if there is no token.
	Get(device replica.Device) (string, error)
	Delete(device replica.Device) error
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

// revokeTimeout is the longest time for the cleanup after an error.
const revokeTimeout = 15 * time.Second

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
	return account.Tokens.Get(device)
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

// Enrolled is the result of Enroll.
type Enrolled struct {
	Device replica.Device
	// CleanupError tells why the token of the old registration is still
	// in the credential store. The new registration is complete.
	CleanupError error
}

// Enroll stores a device token. If the token is not a device token, it
// is the admin token, and Enroll registers a new device with it.
func (account Account) Enroll(ctx context.Context, server, name, token string) (Enrolled, error) {
	found, err := account.Server.Self(ctx, token)
	if err == nil {
		return account.save(server, found, token)
	}
	if !errors.Is(err, vault.ErrUnauthorized) {
		return Enrolled{}, err
	}
	found, deviceToken, err := account.Server.Register(ctx, token, name)
	if err != nil {
		return Enrolled{}, err
	}
	enrolled, err := account.save(server, found, deviceToken)
	if err == nil {
		return enrolled, nil
	}
	// Nobody has the token now, so the device must not stay active. The
	// user possibly stopped the command, so this needs its own context.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	return Enrolled{}, errors.Join(err, account.Server.Revoke(ctx, token, found.DeviceID))
}

// Forget deletes the device token and the registration. The device stays
// active on the server until an admin revokes it.
func (account Account) Forget() (replica.Device, error) {
	device, err := account.Devices.LoadDevice()
	if err != nil {
		return device, err
	}
	if err := account.forget(device); err != nil {
		return device, err
	}
	return device, account.Devices.DeleteDevice()
}

// save stores the token first, so a registration always has a token. It
// then deletes the token of the old registration.
func (account Account) save(server string, found vault.Device, token string) (Enrolled, error) {
	device := replica.Device{Server: server, DeviceID: found.DeviceID, Name: found.Name}
	old, err := account.Devices.LoadDevice()
	if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
		return Enrolled{}, err
	}
	if err := account.Tokens.Set(device, token); err != nil {
		return Enrolled{}, err
	}
	if err := account.Devices.SaveDevice(device); err != nil {
		return Enrolled{}, err
	}
	enrolled := Enrolled{Device: device}
	if old.DeviceID != device.DeviceID || old.Server != device.Server {
		enrolled.CleanupError = account.forget(old)
	}
	return enrolled, nil
}

// forget deletes a token. A token that is not there is not an error.
func (account Account) forget(device replica.Device) error {
	err := account.Tokens.Delete(device)
	if errors.Is(err, replica.ErrNoToken) {
		return nil
	}
	return err
}

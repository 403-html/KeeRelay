// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"testing"

	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// tokens is a credential store in memory.
type tokens struct {
	items                   map[string]string
	getErr, setErr, dropErr error
}

func (tokens *tokens) Set(device replica.Device, token string) error {
	if tokens.setErr == nil {
		tokens.items[device.Server+device.DeviceID] = token
	}
	return tokens.setErr
}

func (tokens *tokens) Get(device replica.Device) (string, error) {
	if token, ok := tokens.items[device.Server+device.DeviceID]; ok {
		return token, tokens.getErr
	}
	return "", replica.ErrNoToken
}

func (tokens *tokens) Delete(device replica.Device) error {
	if tokens.dropErr != nil {
		return tokens.dropErr
	}
	if _, ok := tokens.items[device.Server+device.DeviceID]; !ok {
		return replica.ErrNoToken
	}
	delete(tokens.items, device.Server+device.DeviceID)
	return nil
}

// registrar calls the server use cases without HTTP.
type registrar struct {
	server  *relay.Service
	selfErr error
}

func (registrar registrar) Register(_ context.Context, admin, name string) (vault.Device, string, error) {
	if err := registrar.server.Admin(admin); err != nil {
		return vault.Device{}, "", err
	}
	return registrar.server.Register(name)
}

func (registrar registrar) Revoke(ctx context.Context, _, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return registrar.server.Revoke(deviceID)
}

func (registrar registrar) Self(_ context.Context, token string) (vault.Device, error) {
	if registrar.selfErr != nil {
		return vault.Device{}, registrar.selfErr
	}
	return registrar.server.Authenticate(token)
}

func newAccount(t *testing.T) (client.Account, *tokens, *relay.Service) {
	t.Helper()
	server, store := newServer(t), &tokens{items: map[string]string{}}
	return client.Account{
		Tokens: store, Devices: devicestore.Store{Dir: t.TempDir()}, Server: registrar{server: server},
	}, store, server
}

const address = "https://one"

func wantReady(t *testing.T, account client.Account, server string, want bool) {
	t.Helper()
	ready, err := account.Ready(context.Background(), server)
	must(t, err)
	if ready != want {
		t.Fatalf("ready %v for %s, want %v", ready, server, want)
	}
}

// TestEnroll registers with the admin token and then changes to the
// token of another device.
func TestEnroll(t *testing.T) {
	account, store, server := newAccount(t)
	ctx := context.Background()
	wantReady(t, account, address, false)
	_, err := account.Enroll(ctx, address, "laptop", "wrong")
	wantErr(t, err, vault.ErrUnauthorized)
	store.setErr = errBroken
	_, err = account.Enroll(ctx, address, "laptop", "admin")
	wantErr(t, err, errBroken)
	if devices := server.Devices(); len(devices) != 1 || devices[0].Active() {
		t.Fatalf("devices %+v, want one revoked device", devices)
	}
	store.setErr = nil
	enrolled, err := account.Enroll(ctx, address, "laptop", "admin")
	must(t, err)
	device := enrolled.Device
	saved, err := account.Devices.LoadDevice()
	must(t, err)
	if saved != device || saved.Name != "laptop" || saved.Server != address {
		t.Fatalf("device %+v, want %+v", saved, device)
	}
	wantReady(t, account, address, true)
	wantReady(t, account, "https://two", false)
	_, err = account.Token("https://two")
	wantErr(t, err, replica.ErrServerChanged)
	must(t, server.Revoke(device.DeviceID))
	wantReady(t, account, address, false)

	second, token, err := server.Register("second")
	must(t, err)
	for range 2 {
		_, err = account.Enroll(ctx, address, "ignored", token)
		must(t, err)
		if len(store.items) != 1 || store.items[address+second.DeviceID] != token {
			t.Fatal("the store does not have exactly the new token")
		}
	}
	if len(server.Devices()) != 3 {
		t.Fatal("a device token registered a new device")
	}
}

func TestAccountErrors(t *testing.T) {
	account, store, _ := newAccount(t)
	ctx := context.Background()
	_, err := account.Enroll(ctx, address, "laptop", "admin")
	must(t, err)
	store.getErr = errBroken
	_, err = account.Ready(ctx, address)
	wantErr(t, err, errBroken)
	store.getErr = nil
	account.Server = registrar{selfErr: errBroken}
	_, err = account.Ready(ctx, address)
	wantErr(t, err, errBroken)
	_, err = account.Enroll(ctx, address, "laptop", "admin")
	wantErr(t, err, errBroken)
}

func TestForget(t *testing.T) {
	account, store, _ := newAccount(t)
	_, err := account.Forget()
	wantErr(t, err, replica.ErrNotConfigured)
	_, err = account.Enroll(context.Background(), address, "laptop", "admin")
	must(t, err)
	store.dropErr = errBroken
	_, err = account.Forget()
	wantErr(t, err, errBroken)
	store.dropErr = replica.ErrNoToken
	_, err = account.Forget()
	must(t, err)
	_, err = account.Devices.LoadDevice()
	wantErr(t, err, replica.ErrNotConfigured)
}

// TestEnrollCleanup checks that an old token that stays in the store does
// not end the new registration.
func TestEnrollCleanup(t *testing.T) {
	account, store, server := newAccount(t)
	ctx := context.Background()
	first, err := account.Enroll(ctx, address, "one", "admin")
	must(t, err)
	wantErr(t, first.CleanupError, nil)
	store.dropErr = errBroken
	second, err := account.Enroll(ctx, address, "two", "admin")
	must(t, err)
	wantErr(t, second.CleanupError, errBroken)
	for _, registered := range server.Devices() {
		if !registered.Active() {
			t.Fatalf("device %s is revoked", registered.Name)
		}
	}
	wantReady(t, account, address, true)
}

// TestEnrollOtherServer uses two servers with the same device ID.
func TestEnrollOtherServer(t *testing.T) {
	account, store, server := newAccount(t)
	ctx := context.Background()
	_, token, err := server.Register("one")
	must(t, err)
	_, err = account.Enroll(ctx, address, "", token)
	must(t, err)
	store.dropErr = errBroken
	_, err = account.Enroll(ctx, "https://two", "", token)
	must(t, err)
	if len(store.items) != 2 {
		t.Fatal("the second server replaced the token of the first server")
	}
	store.dropErr = nil
	_, err = account.Enroll(ctx, address, "", token)
	must(t, err)
	if len(store.items) != 1 {
		t.Fatal("the token of the old server stays")
	}
}

// TestEnrollStopped stops the command before the token is stored.
func TestEnrollStopped(t *testing.T) {
	account, store, server := newAccount(t)
	store.setErr = errBroken
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := account.Enroll(ctx, address, "one", "admin")
	wantErr(t, err, errBroken)
	if server.Devices()[0].Active() {
		t.Fatal("the device without a token stays active")
	}
}

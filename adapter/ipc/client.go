// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package ipc

import (
	"context"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

// Client implements the tray.Daemon port with the socket in a directory.
type Client struct{ Dir string }

// Wait returns the report and its number when the number is not after.
func (client Client) Wait(ctx context.Context, after uint64) (status.Report, uint64, error) {
	response, err := client.send(ctx, Request{Command: Wait, After: after})
	return response.Report, response.Number, err
}

// Health describes the daemon and its settings.
func (client Client) Health(ctx context.Context) (status.Health, error) {
	response, err := client.send(ctx, Request{Command: Health})
	if err != nil || response.Health == nil {
		return status.Health{}, err
	}
	return *response.Health, nil
}

// Sync starts one sync soon, also during a pause.
func (client Client) Sync(ctx context.Context) error {
	return client.run(ctx, Request{Command: SyncNow})
}

// Pause stops or starts the automatic sync.
func (client Client) Pause(ctx context.Context, paused bool) error {
	if paused {
		return client.run(ctx, Request{Command: Pause})
	}
	return client.run(ctx, Request{Command: Resume})
}

// Unlock gives the daemon the master password.
func (client Client) Unlock(ctx context.Context, password string) error {
	return client.run(ctx, Request{Command: Unlock, Password: password})
}

// Lock removes the master password from the daemon.
func (client Client) Lock(ctx context.Context) error {
	return client.run(ctx, Request{Command: Lock})
}

// Conflicts returns the conflicts without a choice, without secrets.
func (client Client) Conflicts(ctx context.Context) ([]merge.Comparison, error) {
	response, err := client.send(ctx, Request{Command: Conflicts})
	return response.Conflicts, err
}

// Resolve stores a choice for one conflict.
func (client Client) Resolve(ctx context.Context, key string, choice merge.Choice) error {
	return client.run(ctx, Request{Command: Resolve, Choices: map[string]merge.Choice{key: choice}})
}

// Revisions returns the revisions on the server.
func (client Client) Revisions(ctx context.Context) ([]vault.Revision, error) {
	response, err := client.send(ctx, Request{Command: Revisions})
	return response.Revisions, err
}

// Restore brings back the data of an old revision as a new revision. The
// digest is the one that the user saw.
func (client Client) Restore(ctx context.Context, number uint64, digest string) error {
	return client.run(ctx, Request{Command: Restore, Revision: number, SHA256: digest})
}

// Devices returns the devices of the server. The daemon sends the admin
// token only if the server is still the server in the settings.
func (client Client) Devices(ctx context.Context, server, adminToken string) ([]vault.Device, error) {
	response, err := client.send(ctx, Request{Command: Devices, Server: server, Token: adminToken})
	return response.Devices, err
}

// Revoke revokes a device. The server is the one of the Devices call.
func (client Client) Revoke(ctx context.Context, server, adminToken, deviceID string) error {
	return client.run(ctx, Request{Command: Revoke, Server: server, Token: adminToken, DeviceID: deviceID})
}

// Connect changes the settings and links the database. It returns
// replica.ErrNoToken if it needs a token.
func (client Client) Connect(ctx context.Context, server, database, token string) error {
	return client.run(ctx, Request{Command: Connect, Server: server, Database: database, Token: token})
}

func (client Client) run(ctx context.Context, request Request) error {
	_, err := client.send(ctx, request)
	return err
}

func (client Client) send(ctx context.Context, request Request) (Response, error) {
	return Exchange(ctx, client.Dir, request)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package ipc

import (
	"context"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/setup"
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

// Others returns the number of other active devices on the server.
func (client Client) Others(ctx context.Context) (int, error) {
	response, err := client.send(ctx, Request{Command: Others})
	if err != nil || response.Others == nil {
		return 0, err
	}
	return *response.Others, nil
}

// Connect changes the settings and links the database. It returns
// replica.ErrNoToken if it needs a code.
func (client Client) Connect(ctx context.Context, link setup.Link) error {
	return client.run(ctx, Request{
		Command: Connect, Server: link.Server, Database: link.Database,
		Code: link.Code, CAFile: link.CAFile, Hash: link.Hash,
	})
}

func (client Client) run(ctx context.Context, request Request) error {
	_, err := client.send(ctx, request)
	return err
}

func (client Client) send(ctx context.Context, request Request) (Response, error) {
	return Exchange(ctx, client.Dir, request)
}

// Copies returns the names of the other copies. With a name, the main
// daemon first makes that copy and starts its daemon.
func (client Client) Copies(ctx context.Context, add string) ([]string, error) {
	response, err := client.send(ctx, Request{Command: Copies, Copy: add})
	return response.Copies, err
}

// RemoveCopy stops the daemon of a copy and deletes its settings. The
// copy must leave the server first.
func (client Client) RemoveCopy(ctx context.Context, name string) error {
	_, err := client.send(ctx, Request{Command: Copies, Copy: name, Remove: true})
	return err
}

// Leave revokes the copy on the server and forgets it. The warning tells
// if the server did not revoke it.
func (client Client) Leave(ctx context.Context) (string, error) {
	response, err := client.send(ctx, Request{Command: Leave})
	return response.Warning, err
}

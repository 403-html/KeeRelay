// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Restore brings back the data of an old revision as a new revision. The
// digest is what the user saw, because the server can change its list. For
// the latest revision, it only accepts the old data.
func (service Service) Restore(ctx context.Context, number uint64, digest string) (Result, error) {
	revs, err := service.Remote.Revisions(ctx)
	if err != nil {
		return Result{}, err
	}
	old, err := vault.Find(revs, number)
	if err != nil {
		return Result{}, err
	}
	if old.SHA256 != digest {
		return Result{}, replica.ErrNotRestored
	}
	// All checks of the daemon stay on. First the local changes go into the
	// history. After a failure, this also completes the old call.
	opts := Options{Background: true, AcceptSHA: digest}
	result, err := service.Sync(ctx, opts)
	if err != nil {
		return result, err
	}
	if result.Conflict != nil {
		return result, replica.ErrUnresolved
	}
	latest, _ := vault.Latest(revs)
	if number == latest.Number || result.Base.SHA256 == digest {
		return result, nil
	}
	return service.restoreRemote(ctx, old, result.Base, opts)
}

// restoreRemote makes the new revision on the server and downloads it.
func (service Service) restoreRemote(ctx context.Context, old vault.Revision, base replica.Synced, opts Options) (Result, error) {
	if err := service.Files.Idle(service.Database); err != nil {
		return Result{}, err
	}
	rev, err := service.Remote.Restore(ctx, old.Number, vault.Preconditions{IfMatch: vault.ETag(base.Revision)})
	if err != nil {
		return Result{}, err
	}
	if rev.SHA256 != old.SHA256 {
		return Result{}, replica.ErrNotRestored
	}
	result, err := service.Sync(ctx, opts)
	if err == nil && result.Base.SHA256 != old.SHA256 {
		err = replica.ErrNotRestored
	}
	return result, err
}

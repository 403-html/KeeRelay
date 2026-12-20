// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Setup links the local database to the vault and syncs it. It uploads
// the first revision, links a copy of a revision or downloads the vault.
// The options are for the sync.
func (service Service) Setup(ctx context.Context, opts Options) (Result, error) {
	state, err := service.States.Load()
	linked := err == nil
	if !linked && !errors.Is(err, replica.ErrNotLinked) {
		return Result{}, err
	}
	if linked {
		if err := service.checkVault(ctx, state); err != nil {
			return Result{}, err
		}
	}
	data, err := service.readChecked(service.Database)
	if errors.Is(err, replica.ErrMissing) {
		if service.otherFile(state) {
			return Result{}, replica.ErrOtherFile
		}
		return service.replaceMissing(ctx, state, opts)
	}
	if err != nil {
		return Result{}, err
	}
	if !linked {
		if err := service.link(ctx, data); err != nil {
			return Result{}, err
		}
	}
	return service.Sync(ctx, opts)
}

// checkVault accepts a new server address only if the server has the
// base revision. Otherwise it is another vault.
func (service Service) checkVault(ctx context.Context, state replica.State) error {
	if state.Server == service.Server {
		return nil
	}
	revs, err := service.Remote.Revisions(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(revs, func(rev vault.Revision) bool { return replica.SyncedOf(rev) == state.Base }) {
		return replica.ErrOtherVault
	}
	state.Server = service.Server
	return service.States.Save(state)
}

// otherFile reports if the config has a new path, but the file at the
// linked path still exists. It is false without a link.
func (service Service) otherFile(state replica.State) bool {
	if state.Database == service.Database {
		return false
	}
	_, err := service.Files.Read(state.Database)
	return !errors.Is(err, replica.ErrMissing)
}

// replaceMissing makes the local file. A linked file comes back as it was
// at the last sync. The sync then checks the new revisions as always.
func (service Service) replaceMissing(ctx context.Context, state replica.State, opts Options) (Result, error) {
	if state.Last() == "" {
		return service.download(ctx, opts)
	}
	data, err := service.baseData(ctx, state)
	if err != nil {
		return Result{}, err
	}
	if err := service.Files.Create(service.Database, data); err != nil {
		return Result{}, err
	}
	result, err := service.Sync(ctx, opts)
	result.Operations = slices.Insert(result.Operations, 0, replica.Restore)
	return result, err
}

// link finds the revision that the local database is a copy of. That
// revision is the common ancestor, also if it is not the latest.
func (service Service) link(ctx context.Context, data []byte) error {
	revs, err := service.Remote.Revisions(ctx)
	if err != nil {
		return err
	}
	if len(revs) == 0 {
		// The vault is empty, so the sync uploads the first revision.
		return service.States.Save(service.newState(replica.Synced{}))
	}
	sum := vault.Sum(data)
	copies := slices.DeleteFunc(revs, func(rev vault.Revision) bool { return rev.SHA256 != sum })
	latest, ok := vault.Latest(copies)
	if !ok {
		return replica.ErrNoAncestor
	}
	return service.saveLink(replica.SyncedOf(latest), data, "")
}

// download writes the latest revision to a new file. It never replaces
// a file.
func (service Service) download(ctx context.Context, opts Options) (Result, error) {
	latest, err := service.Remote.Latest(ctx)
	if errors.Is(err, vault.ErrNotFound) {
		return Result{}, fmt.Errorf("the vault is empty and there is no file to upload: %s", service.Database)
	}
	if err != nil {
		return Result{}, err
	}
	base := replica.SyncedOf(latest)
	data, err := service.fetch(ctx, base)
	if err != nil {
		return Result{}, err
	}
	if err := service.Files.Create(service.Database, data); err != nil {
		return Result{}, err
	}
	if err := service.saveLink(base, data, base.SHA256); err != nil {
		return Result{}, err
	}
	result, err := service.Sync(ctx, opts)
	result.Operations = slices.Insert(result.Operations, 0, replica.Download)
	return result, err
}

func (service Service) newState(base replica.Synced) replica.State {
	state := replica.State{
		Version: replica.StateVersion, Server: service.Server, Database: service.Database,
	}
	if base.Revision == 0 {
		return state
	}
	return state.Advance(base)
}

// saveLink stores the first common ancestor. received is the digest of a
// downloaded file.
func (service Service) saveLink(base replica.Synced, data []byte, received string) error {
	if err := service.States.SaveSnapshot(data); err != nil {
		return err
	}
	state := service.newState(base)
	state.Received = received
	return service.States.Save(state)
}

func (service Service) readChecked(path string) ([]byte, error) {
	data, err := service.Files.Read(path)
	if err != nil {
		return nil, err
	}
	if err := service.Databases.Check(data); err != nil {
		return nil, fmt.Errorf("local database: %w", err)
	}
	return data, nil
}

// fetch downloads a revision and checks its digest and its structure.
func (service Service) fetch(ctx context.Context, rev replica.Synced) ([]byte, error) {
	data, err := service.Remote.Download(ctx, rev.Revision)
	if err != nil {
		return nil, err
	}
	if vault.Sum(data) != rev.SHA256 {
		return nil, fmt.Errorf("revision %d: %w", rev.Revision, vault.ErrDigest)
	}
	if err := service.Databases.Check(data); err != nil {
		return nil, fmt.Errorf("revision %d: %w", rev.Revision, err)
	}
	return data, nil
}

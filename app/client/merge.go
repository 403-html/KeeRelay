// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// versions are the three decrypted databases of a merge.
type versions struct {
	base, local, remote *gkp.Database
}

// merge merges the remote revision into the local database. The next
// step then uploads the result like any other local change.
func (run *syncRun) merge(ctx context.Context, src sources) (bool, error) {
	if conflict := run.state.Conflict; conflict != nil && len(conflict.Open()) > 0 {
		return true, nil
	}
	remote := replica.SyncedOf(src.latest)
	remoteData, err := run.remoteData(ctx, src)
	if err != nil {
		return false, err
	}
	baseData, err := run.baseData(ctx)
	if err != nil {
		return false, err
	}
	dbs, err := run.service.open(src.data, baseData, remoteData, run.state.Base, remote)
	if err != nil {
		return false, err
	}
	merged, err := run.mergeVersions(dbs)
	if err != nil {
		return false, err
	}
	if items := replica.Blocking(merged.Plan); len(items) > 0 {
		return true, run.holdConflict(src, remote, remoteData, items)
	}
	return run.applyMerge(src, remote, remoteData, merged.Database)
}

// mergeVersions merges with the choices of the user. A choice without a
// conflict is not valid, so all choices are dropped then.
func (run *syncRun) mergeVersions(dbs versions) (*merge.Result, error) {
	key, err := masterKey(dbs, run.opts.AcceptKey)
	if err != nil {
		return nil, err
	}
	var opts merge.Options
	if run.state.Conflict != nil {
		opts.Resolutions = run.state.Conflict.Choices
	}
	merged, err := merge.Merge(dbs.base, dbs.local, dbs.remote, opts)
	if errors.Is(err, merge.ErrResolve) {
		run.result.Dropped, run.state.Conflict = true, nil
		merged, err = merge.Merge(dbs.base, dbs.local, dbs.remote, merge.Options{})
	}
	if err != nil {
		return nil, err
	}
	merged.Database.Credentials = key
	run.result.Plan = merged.Plan
	run.result.Summary = merge.NewReport(merged.Plan, merge.Labels{}).Summary
	return merged, nil
}

// holdConflict stores the conflicts. It keeps the choices that are valid
// and changes neither the local database nor the vault.
func (run *syncRun) holdConflict(src sources, remote replica.Synced, remoteData []byte, items []merge.Conflict) error {
	conflict := &replica.Conflict{LocalSHA256: src.sum, Remote: remote, Choices: map[string]merge.Choice{}}
	if old := run.state.Conflict; old != nil {
		conflict.Items, conflict.Choices = old.Items, old.Choices
	}
	conflict.Items = append(conflict.Items, items...)
	run.state.Conflict = conflict
	if !run.opts.DryRun {
		if err := run.service.States.SaveSnapshot(remoteData); err != nil {
			return err
		}
	}
	return run.save()
}

// applyMerge replaces the local database. It records the merge first, so
// that a crash after the replacement does not merge a second time.
func (run *syncRun) applyMerge(src sources, remote replica.Synced, remoteData []byte, merged *gkp.Database) (bool, error) {
	if run.opts.DryRun {
		return run.did(replica.Merge), nil
	}
	data, err := run.service.Databases.Encode(merged)
	if err != nil {
		return false, err
	}
	if err := run.service.States.SaveSnapshot(remoteData); err != nil {
		return false, err
	}
	run.state.Merging = &replica.Merging{ResultSHA256: vault.Sum(data), Remote: remote}
	if err := run.save(); err != nil {
		return false, err
	}
	if err := run.service.Files.Replace(run.replacement(src, data)); err != nil {
		return false, err
	}
	if err := run.written(src.data, data); err != nil {
		return false, err
	}
	// The local database now has all changes of the remote revision. So
	// the remote revision is the common ancestor from here on.
	if err := run.advance(remote, remoteData); err != nil {
		return false, err
	}
	run.did(replica.Merge)
	return false, nil
}

// remoteData returns the latest revision. A stored conflict has it
// already as a snapshot.
func (run *syncRun) remoteData(ctx context.Context, src sources) ([]byte, error) {
	if run.state.Conflict != nil {
		if data, err := run.service.States.Snapshot(src.latest.SHA256); err == nil {
			return data, nil
		}
	}
	return run.fetchLatest(ctx, src)
}

// baseData returns the ancestor of the merge.
func (run *syncRun) baseData(ctx context.Context) ([]byte, error) {
	if run.ancestor != nil {
		return run.ancestor, nil
	}
	return run.service.baseData(ctx, run.state)
}

// baseData returns the common ancestor. If the snapshot is damaged, the
// server possibly still has the revision.
func (service Service) baseData(ctx context.Context, state replica.State) ([]byte, error) {
	data, err := service.States.Snapshot(state.Last())
	if !errors.Is(err, replica.ErrBaseLost) {
		return data, err
	}
	data, err = service.fetch(ctx, state.Base)
	if errors.Is(err, vault.ErrNotFound) {
		return nil, replica.ErrBaseLost
	}
	return data, err
}

// open decrypts the three databases. The local database comes first,
// because the user knows its password.
func (service Service) open(localData, baseData, remoteData []byte, base, remote replica.Synced) (versions, error) {
	var dbs versions
	for _, item := range []struct {
		label  string
		data   []byte
		target **gkp.Database
	}{
		{"local database", localData, &dbs.local},
		{fmt.Sprintf("remote revision %d", remote.Revision), remoteData, &dbs.remote},
		{fmt.Sprintf("common ancestor, revision %d", base.Revision), baseData, &dbs.base},
	} {
		db, err := service.Databases.Open(item.label, item.data)
		if err != nil {
			return dbs, fmt.Errorf("%s: %w", item.label, err)
		}
		*item.target = db
	}
	return dbs, nil
}

// masterKey returns the master key for the merged database. A key that
// one side changed wins. The user must accept a key of the remote side,
// because a server could send a file with an old, unsafe key.
func masterKey(dbs versions, accept bool) (*gkp.DBCredentials, error) {
	base, local, remote := dbs.base.Credentials, dbs.local.Credentials, dbs.remote.Credentials
	switch {
	case sameKey(local, remote), sameKey(base, remote):
		return local, nil
	case !sameKey(base, local):
		return nil, replica.ErrKeys
	case !accept:
		return nil, replica.ErrNewKey
	}
	return remote, nil
}

func sameKey(left, right *gkp.DBCredentials) bool {
	return bytes.Equal(left.Passphrase, right.Passphrase) &&
		bytes.Equal(left.Key, right.Key) && bytes.Equal(left.Windows, right.Windows)
}

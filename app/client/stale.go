// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"errors"
	"fmt"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// written records a replacement of the local file. Each side must have a
// snapshot, so that a later sync can compare the local file with them.
func (run *syncRun) written(old, data []byte) error {
	for _, snapshot := range [][]byte{old, data} {
		if err := run.service.States.SaveSnapshot(snapshot); err != nil {
			return err
		}
	}
	run.state.Written = &replica.Written{Old: vault.Sum(old), New: vault.Sum(data)}
	return nil
}

// checkStale finds a local file that an app saved from the data before
// the last replacement. Then the merge uses that data as the ancestor.
// An app encrypts again at each save, so a known digest is a user copy.
func (run *syncRun) checkStale(operation replica.Operation, src sources) (replica.Operation, error) {
	run.ancestor = nil
	written := run.state.Written
	if written == nil || src.sum == written.New || run.state.HasSeen(src.sum) ||
		operation != replica.Upload && operation != replica.Merge {
		return operation, nil
	}
	old, err := run.service.States.Snapshot(written.Old)
	stale := false
	if err == nil {
		stale, err = run.isStale(old, written.New, src.data)
	}
	// Without the snapshots, there is nothing to compare with.
	if err != nil && !errors.Is(err, replica.ErrBaseLost) {
		return "", err
	}
	if stale {
		run.ancestor = old
		return replica.Merge, nil
	}
	run.state.Written = nil
	return operation, run.save()
}

// isStale decrypts the three files and compares them.
func (run *syncRun) isStale(old []byte, newSHA string, local []byte) (bool, error) {
	data, err := run.service.States.Snapshot(newSHA)
	if err != nil {
		return false, err
	}
	var dbs versions
	for _, item := range []struct {
		label string
		data  []byte
		dbs   **gkp.Database
	}{
		{"local database", local, &dbs.local},
		{"database before the last sync", old, &dbs.base},
		{"database of the last sync", data, &dbs.remote},
	} {
		if *item.dbs, err = run.service.Databases.Open(item.label, item.data); err != nil {
			return false, fmt.Errorf("%s: %w", item.label, err)
		}
	}
	return merge.Stale(dbs.base, dbs.remote, dbs.local)
}

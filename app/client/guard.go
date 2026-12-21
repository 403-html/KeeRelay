// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"
	"fmt"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
)

// maxShrink is how many times smaller a local file can become.
const maxShrink = 2

// guardUpload stops a background sync before it publishes a database that
// the user possibly put there by accident.
func (run *syncRun) guardUpload(ctx context.Context, src sources) error {
	if !run.opts.Background || run.state.Last() == "" {
		return nil
	}
	if run.state.HasSeen(src.sum) {
		return replica.ErrOldLocal
	}
	old, err := run.service.baseData(ctx, run.state)
	if err != nil {
		return err
	}
	if run.service.Databases.Unlocked() {
		return run.service.checkRelated("local database", src.data, "database of the last sync", old)
	}
	if len(src.data)*maxShrink < len(old) {
		return replica.ErrSmaller
	}
	return nil
}

// unchecked reports if nobody looks at a download: not the user, and not
// the daemon with the password.
func (run *syncRun) unchecked() bool {
	return run.opts.Background && !run.service.Databases.Unlocked()
}

// limitDownload stops unchecked downloads after a flood of revisions.
func (run *syncRun) limitDownload() error {
	if !run.unchecked() {
		return nil
	}
	state, err := run.state.Limit(run.service.Now())
	if err == nil {
		return nil
	}
	run.state = state
	if saveErr := run.save(); saveErr != nil {
		return saveErr
	}
	return err
}

// allow ends a stop after each complete sync of the user.
func (run *syncRun) allow() error {
	if run.opts.Background || len(run.state.Replaced) == 0 {
		return nil
	}
	run.state = run.state.Allow()
	return run.save()
}

// replaceWithRemote replaces the local file with a downloaded revision.
// Only a complete replacement counts. The caller saves the state.
func (run *syncRun) replaceWithRemote(src sources, remote replica.Synced, data []byte) error {
	if run.opts.Background && run.service.Databases.Unlocked() {
		label := fmt.Sprintf("remote revision %d", remote.Revision)
		if err := run.service.checkRelated(label, data, "local database", src.data); err != nil {
			return err
		}
	}
	if err := run.service.Files.Replace(run.replacement(src, data)); err != nil {
		return err
	}
	if err := run.written(src.data, data); err != nil {
		return err
	}
	run.state.Received = remote.SHA256
	if run.unchecked() {
		run.state = run.state.Count(run.service.Now())
	} else {
		run.state = run.state.Allow()
	}
	return nil
}

// keepReceived makes a backup of a downloaded version before an upload. An
// app without a reload can save old data over it, and nobody sees this.
func (run *syncRun) keepReceived() error {
	if run.state.Base.SHA256 != run.state.Received {
		return nil
	}
	data, err := run.service.States.Snapshot(run.state.Received)
	if errors.Is(err, replica.ErrBaseLost) {
		return nil
	}
	if err != nil {
		return err
	}
	return run.service.Files.Keep(data)
}

func (run *syncRun) replacement(src sources, data []byte) replica.Replacement {
	return replica.Replacement{
		Path: run.state.Database, OldSHA: src.sum, Data: data,
		Received: src.sum == run.state.Received, WhenIdle: run.opts.Background,
	}
}

// checkRelated decrypts two databases. It returns replica.ErrUnrelated if
// they are not copies of one database.
func (service Service) checkRelated(newLabel string, newData []byte, oldLabel string, oldData []byte) error {
	newer, err := service.Databases.Open(newLabel, newData)
	if err != nil {
		return err
	}
	older, err := service.Databases.Open(oldLabel, oldData)
	if err != nil {
		return err
	}
	if !merge.Related(newer, older) {
		return replica.ErrUnrelated
	}
	return nil
}

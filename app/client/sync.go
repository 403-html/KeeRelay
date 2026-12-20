// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Limits of the retry policy. The delay doubles after each failure.
const (
	maxSteps    = 6
	firstDelay  = 250 * time.Millisecond
	delayFactor = 2
)

// Options control a sync.
type Options struct {
	// DryRun computes the next operation. It changes nothing on the
	// device and nothing on the server.
	DryRun bool
}

// Result is the outcome of a sync. It has no database content.
type Result struct {
	// Operations are the completed operations, in their order.
	Operations []replica.Operation
	Base       replica.Synced
	// Summary and Plan describe the merge, if there was one.
	Summary merge.Summary
	Plan    merge.Plan
	// Conflict is not nil if the merge needs choices of the user.
	Conflict *replica.Conflict
	// Dropped is true if a database changed after the user made choices.
	Dropped bool
	// AckError tells why the server did not record the merge base.
	AckError error
}

// Sync brings the local database and the vault to the same revision.
// It tries again after a stale revision and after a network failure.
func (service Service) Sync(ctx context.Context, opts Options) (Result, error) {
	state, err := service.States.Load()
	if err != nil {
		return Result{}, err
	}
	if state, err = service.checkPath(state); err != nil {
		return Result{}, err
	}
	run := &syncRun{service: service, opts: opts, state: state}
	delay := firstDelay
	var last error
	for range maxSteps {
		done, err := run.step(ctx)
		if done {
			return run.finish(ctx)
		}
		last = err
		if err == nil {
			continue
		}
		if !retryable(err) {
			break
		}
		if err := service.Pause(ctx, delay); err != nil {
			return run.result, err
		}
		delay *= delayFactor
	}
	if last == nil {
		// Other devices published a revision after each merge.
		last = vault.ErrStale
	}
	return run.result, last
}

// checkPath accepts a new path only for the same database. Otherwise the
// sync would upload another database as a change of this one.
func (service Service) checkPath(state replica.State) (replica.State, error) {
	if state.Server != service.Server {
		return state, replica.ErrServerChanged
	}
	data, err := service.Files.Read(service.Database)
	if err != nil {
		return state, err
	}
	if service.otherFile(state) && vault.Sum(data) != state.Base.SHA256 {
		return state, replica.ErrOtherFile
	}
	state.Database = service.Database
	return state, nil
}

func retryable(err error) bool {
	return slices.ContainsFunc([]error{
		vault.ErrStale, replica.ErrUnavailable, replica.ErrLocalChanged,
	}, func(target error) bool { return errors.Is(err, target) })
}

// syncRun is the state of one sync.
type syncRun struct {
	service Service
	opts    Options
	state   replica.State
	result  Result
}

// sources are the two databases of a step. The data of the latest
// revision is not here, because most operations do not need it.
type sources struct {
	data   []byte
	sum    string
	latest vault.Revision
}

// step does one operation. It returns true if nothing is left to do.
func (run *syncRun) step(ctx context.Context) (bool, error) {
	src, err := run.read(ctx)
	if err != nil {
		return false, err
	}
	if err := run.recover(ctx, src); err != nil {
		return false, err
	}
	operation, err := replica.Decide(run.state.Base, src.sum, src.latest)
	if err != nil {
		return false, err
	}
	run.dropOldConflict(src)
	switch operation {
	case replica.Adopt:
		return true, run.advance(replica.SyncedOf(src.latest), src.data)
	case replica.Upload:
		return run.upload(ctx, src)
	case replica.Download:
		return run.download(ctx, src)
	case replica.Merge:
		return run.merge(ctx, src)
	}
	return true, nil
}

func (run *syncRun) read(ctx context.Context) (sources, error) {
	data, err := run.service.Files.Read(run.state.Database)
	if err != nil {
		return sources{}, err
	}
	latest, err := run.service.Remote.Latest(ctx)
	if err != nil && !errors.Is(err, vault.ErrNotFound) {
		return sources{}, err
	}
	return sources{data: data, sum: vault.Sum(data), latest: latest}, nil
}

// recover completes the records of an operation that stopped early.
func (run *syncRun) recover(ctx context.Context, src sources) error {
	if run.state.Uploading == "" && run.state.Merging == nil {
		return nil
	}
	var revs []vault.Revision
	if run.state.Uploading != "" {
		var err error
		if revs, err = run.service.Remote.Revisions(ctx); err != nil {
			return err
		}
	}
	run.state = run.state.Recover(src.sum, revs)
	return run.save()
}

func (run *syncRun) dropOldConflict(src sources) {
	conflict := run.state.Conflict
	if conflict == nil || conflict.Matches(src.sum, replica.SyncedOf(src.latest)) {
		return
	}
	run.result.Dropped = run.result.Dropped || len(conflict.Choices) > 0
	run.state.Conflict = nil
}

func (run *syncRun) upload(ctx context.Context, src sources) (bool, error) {
	if err := run.service.Databases.Check(src.data); err != nil {
		return false, err
	}
	if run.opts.DryRun {
		return run.did(replica.Upload), nil
	}
	if err := run.service.States.SaveSnapshot(src.data); err != nil {
		return false, err
	}
	run.state.Uploading = src.sum
	if err := run.save(); err != nil {
		return false, err
	}
	rev, err := run.service.Remote.Upload(ctx, vault.Upload{
		Preconditions: preconditions(src.latest), Digest: vault.FormatDigest(src.sum), Data: src.data,
	})
	if err != nil {
		return false, err
	}
	if rev.SHA256 != src.sum {
		return false, vault.ErrDigest
	}
	if err := run.advance(replica.SyncedOf(rev), src.data); err != nil {
		return false, err
	}
	return run.did(replica.Upload), nil
}

func preconditions(latest vault.Revision) vault.Preconditions {
	if latest.Number == 0 {
		return vault.Preconditions{IfNoneMatch: "*"}
	}
	return vault.Preconditions{IfMatch: latest.ETag()}
}

func (run *syncRun) download(ctx context.Context, src sources) (bool, error) {
	if run.opts.DryRun {
		return run.did(replica.Download), nil
	}
	remote := replica.SyncedOf(src.latest)
	data, err := run.fetchLatest(ctx, remote)
	if err != nil {
		return false, err
	}
	if err := run.service.Files.Replace(run.state.Database, src.sum, data); err != nil {
		return false, err
	}
	if err := run.advance(remote, data); err != nil {
		return false, err
	}
	return run.did(replica.Download), nil
}

// fetchLatest downloads the latest revision. If the server deleted the
// revision after it listed it, then there is a newer revision.
func (run *syncRun) fetchLatest(ctx context.Context, rev replica.Synced) ([]byte, error) {
	data, err := run.service.fetch(ctx, rev)
	if errors.Is(err, vault.ErrNotFound) {
		return nil, vault.ErrStale
	}
	return data, err
}

// did records a completed operation. It always returns true.
func (run *syncRun) did(operation replica.Operation) bool {
	run.result.Operations = append(run.result.Operations, operation)
	return true
}

// advance records a new common ancestor and its snapshot. The snapshot
// comes first, so the state never names a snapshot that is not there.
func (run *syncRun) advance(base replica.Synced, data []byte) error {
	if !run.opts.DryRun {
		if err := run.service.States.SaveSnapshot(data); err != nil {
			return err
		}
	}
	run.state = run.state.Advance(base)
	return run.save()
}

func (run *syncRun) save() error {
	if run.opts.DryRun {
		return nil
	}
	return run.service.States.Save(run.state)
}

// finish tells the server the merge base. A failure here does not undo
// the sync. The next sync tells the server again.
func (run *syncRun) finish(ctx context.Context) (Result, error) {
	run.result.Base = run.state.Base
	run.result.Conflict = run.state.Conflict
	base := run.state.Base.Revision
	if run.opts.DryRun || base == run.state.Acknowledged {
		return run.result, nil
	}
	if err := run.service.Remote.Acknowledge(ctx, base); err != nil {
		run.result.AckError = err
		return run.result, nil
	}
	run.state.Acknowledged = base
	return run.result, run.save()
}

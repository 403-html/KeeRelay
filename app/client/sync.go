// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"context"
	"errors"
	"fmt"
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
	// AcceptRevision is the number of a revision with old data that the
	// user accepts, for example after a restore on the server.
	AcceptRevision uint64
	// AcceptSHA is the digest of old data that the user accepts.
	AcceptSHA string
	// AcceptKey accepts a master key that another device changed.
	AcceptKey bool
	// Background is for a sync that the user did not start. It has more
	// checks, see guard.go. If the server is not available or the file
	// changes, it ends, because the caller has its own schedule.
	Background bool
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
	run := &syncRun{service: service, opts: opts, state: state, opened: newOpened(service.Databases)}
	if err := run.checkPath(); err != nil {
		return Result{}, err
	}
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
		if !opts.retryable(err) {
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

// InSync reports if the local database is the last synced revision, and
// if the number is that revision. The number 0 is not compared.
func (service Service) InSync(number uint64) bool {
	state, err := service.States.Load()
	if err != nil || state.Server != service.Server || state.Database != service.Database {
		return false
	}
	if number != 0 && number != state.Base.Revision {
		return false
	}
	data, err := service.Files.Read(service.Database)
	return err == nil && vault.Sum(data) == state.Base.SHA256
}

// checkPath accepts a new path only for the same database. Otherwise the
// sync would upload another database as a change of this one.
func (run *syncRun) checkPath() error {
	if run.state.Server != run.service.Server {
		return replica.ErrServerChanged
	}
	if run.state.Database == run.service.Database {
		return nil
	}
	data, err := run.service.Files.Read(run.service.Database)
	if err != nil {
		return err
	}
	if err := run.checkSame(data); err != nil {
		return err
	}
	run.state.Database = run.service.Database
	return run.save()
}

// checkSame makes sure that a file at a new path is the linked database.
// For a changed file, it must decrypt the file and the common ancestor.
func (run *syncRun) checkSame(data []byte) error {
	service, last := run.service, run.state.Last()
	if last == "" || vault.Sum(data) == last {
		return nil
	}
	if service.otherFile(run.state) {
		return replica.ErrOtherFile
	}
	old, err := service.States.Snapshot(last)
	if err != nil {
		return err
	}
	if err := service.Databases.Check(data); err != nil {
		return err
	}
	err = run.opened.checkRelated("database at the new path", data, "database of the last sync", old)
	if errors.Is(err, replica.ErrUnrelated) {
		return replica.ErrOtherFile
	}
	return err
}

func (opts Options) retryable(err error) bool {
	if opts.Background && !errors.Is(err, vault.ErrStale) {
		return false
	}
	return slices.ContainsFunc([]error{
		vault.ErrStale, replica.ErrUnavailable, replica.ErrLocalChanged,
	}, func(target error) bool { return errors.Is(err, target) })
}

// syncRun is the state of one sync.
type syncRun struct {
	service Service
	opened  opened
	opts    Options
	state   replica.State
	result  Result
	// ancestor replaces the common ancestor in a merge, see checkStale.
	ancestor []byte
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
	if operation, err = run.check(operation, src); err != nil {
		return false, err
	}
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

// check runs the checks before an operation. It can change the operation.
func (run *syncRun) check(operation replica.Operation, src sources) (replica.Operation, error) {
	if err := run.checkOldData(operation, src.latest); err != nil {
		return "", err
	}
	operation, err := run.checkStale(operation, src)
	if err != nil {
		return "", err
	}
	return operation, run.checkIdle(operation)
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

// checkOldData stops before the sync goes back to data that the device had
// before. A server can do that after a restore or in an attack.
func (run *syncRun) checkOldData(operation replica.Operation, latest vault.Revision) error {
	if operation != replica.Download && operation != replica.Merge || !run.state.IsOld(latest.SHA256) {
		return nil
	}
	if run.opts.AcceptRevision != latest.Number && run.opts.AcceptSHA != latest.SHA256 {
		return fmt.Errorf("revision %d: %w. If you restored it on purpose, run sync -accept-revision %d",
			latest.Number, replica.ErrOldData, latest.Number)
	}
	run.state = run.state.Forget(latest.SHA256)
	return nil
}

// checkIdle stops before a download if the local file must not change now.
func (run *syncRun) checkIdle(operation replica.Operation) error {
	if !run.opts.Background || operation != replica.Download && operation != replica.Merge {
		return nil
	}
	return run.service.Files.Idle(run.state.Database)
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
	if err := run.guardUpload(ctx, src); err != nil {
		return false, err
	}
	if run.opts.DryRun {
		return run.did(replica.Upload), nil
	}
	if err := run.service.States.SaveSnapshot(src.data); err != nil {
		return false, err
	}
	if err := run.keepReceived(); err != nil {
		return false, err
	}
	run.state = run.state.Send(src.sum)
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
	if err := run.limitDownload(); err != nil {
		return false, err
	}
	remote := replica.SyncedOf(src.latest)
	data, err := run.fetchLatest(ctx, src)
	if err != nil {
		return false, err
	}
	if err := run.replaceWithRemote(src, remote, data); err != nil {
		return false, err
	}
	if err := run.advance(remote, data); err != nil {
		return false, err
	}
	return run.did(replica.Download), nil
}

// fetchLatest downloads the latest revision. If the server deleted the
// revision after it listed it, then there is a newer revision.
func (run *syncRun) fetchLatest(ctx context.Context, src sources) ([]byte, error) {
	data, err := run.service.fetch(ctx, replica.SyncedOf(src.latest))
	if errors.Is(err, vault.ErrNotFound) {
		return nil, vault.ErrStale
	}
	if err == nil && run.opts.Background && run.service.Databases.Unlocked() {
		err = run.service.Databases.CheckCost(data, src.data)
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
	if err := run.allow(); err != nil {
		return run.result, err
	}
	run.result.Base = run.state.Base
	run.result.Conflict = run.state.Conflict
	base := run.state.Base.Revision
	acknowledged := base == run.state.Acknowledged && run.service.DeviceID == run.state.AckDevice
	if run.opts.DryRun || acknowledged {
		return run.result, nil
	}
	if err := run.service.Remote.Acknowledge(ctx, base); err != nil {
		run.result.AckError = err
		return run.result, nil
	}
	run.state.Acknowledged, run.state.AckDevice = base, run.service.DeviceID
	return run.result, run.save()
}

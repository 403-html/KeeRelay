// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package daemon

import (
	"context"
	"time"

	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
)

// Limits of the daemon.
const (
	// settleTries is how often the daemon looks for a stable file.
	settleTries = 15
	// maxJump is the longest pause of the clock that is not a sleep.
	maxJump = 30 * time.Second
	// maxReconnect is the longest wait before a new event stream.
	maxReconnect = time.Minute
)

// Run syncs until the context ends. Call it only once.
func (service *Service) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.follow(ctx)
	}()
	service.last = service.config.Now()
	for ctx.Err() == nil {
		if service.needed() {
			service.attempt(ctx)
		}
		service.last = service.config.Now()
		service.sleep(ctx)
	}
	<-done
}

// sleep waits for a hint or for the next tick.
func (service *Service) sleep(ctx context.Context) {
	timer := time.NewTimer(service.config.Tick)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-service.wake:
	case <-timer.C:
	}
}

// follow keeps the event stream open. Without a stream, the daemon asks
// the server more often.
func (service *Service) follow(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		err := service.config.Vault.Watch(ctx, func(number uint64) {
			failures = 0
			service.setLive(true)
			service.hint(func(hints *hints) { hints.see(number) })
		})
		service.setLive(false)
		if ctx.Err() != nil {
			return
		}
		failures++
		if failures == 1 {
			service.config.Log.Failed("event stream", err)
		}
		_ = pause(ctx, status.Backoff(failures, maxReconnect))
	}
}

// see records a revision from the event stream. The number 0 means that
// the stream is new, and that the daemon possibly missed events.
func (hints *hints) see(number uint64) {
	if number == 0 {
		hints.force = true
		return
	}
	hints.remote = number
}

func (service *Service) setLive(live bool) {
	service.lock.Lock()
	defer service.lock.Unlock()
	service.live = live
}

// needed takes the hints and reports if a sync is necessary now.
func (service *Service) needed() bool {
	now := service.config.Now()
	// The monotonic clock can stop during a sleep. Compare the wall clock.
	slept := now.Round(0).Sub(service.last.Round(0)).Abs() > service.config.Tick+maxJump
	service.lock.Lock()
	taken, report := service.hints, service.report
	service.hints = hints{}
	due := now.Round(0).Sub(service.tried.Round(0)) >= status.Delay(report.State, service.failures, service.live)
	service.lock.Unlock()
	if report.Paused {
		return false
	}
	if taken.force || slept || due {
		return true
	}
	if !taken.local && taken.remote == 0 {
		return false
	}
	// KeeRelay makes file events and revisions too. Ignore these.
	return report.State != status.Synced || !service.config.Vault.InSync(taken.remote)
}

// attempt does one sync and records the result.
func (service *Service) attempt(ctx context.Context) {
	err := service.settle(ctx)
	var result client.Result
	if err == nil {
		service.begin()
		result, err = service.config.Vault.Sync(ctx)
	}
	if ctx.Err() != nil {
		// The daemon stops. This is not a failure of the sync.
		return
	}
	service.record(result, err)
}

// settle waits until no program writes the file. A file can be missing
// for a short time while a program saves it.
func (service *Service) settle(ctx context.Context) error {
	stamp := service.config.Vault.Stamp()
	if stamp == service.settled {
		return nil
	}
	service.show(status.Pending)
	for range settleTries {
		if err := pause(ctx, service.config.Settle); err != nil {
			return err
		}
		next := service.config.Vault.Stamp()
		if next == stamp && next != "" {
			service.settled = stamp
			return nil
		}
		stamp = next
	}
	if stamp != "" {
		return replica.ErrBusy
	}
	service.settled = ""
	return nil
}

func (service *Service) record(result client.Result, err error) {
	service.tried = service.config.Now()
	if err == nil {
		service.failures = 0
	} else {
		service.failures++
	}
	if len(result.Operations) > 0 || result.Dropped {
		service.config.Log.Completed(result)
	}
	if result.AckError != nil {
		service.config.Log.Failed("acknowledge", result.AckError)
	}
	conflicts := 0
	if result.Conflict != nil {
		conflicts = len(result.Conflict.Open())
	}
	service.save(func(report *status.Report) {
		report.State, report.Message = status.After(err, conflicts), ""
		if err != nil {
			report.Message = err.Error()
			return
		}
		report.Conflicts = conflicts
		report.Revision, report.Checked = result.Base.Revision, service.tried
	})
}

// begin drops the hints so far, because the sync reads both sides again.
func (service *Service) begin() {
	service.lock.Lock()
	service.hints = hints{}
	service.lock.Unlock()
	service.show(status.Synchronizing)
}

func (service *Service) show(state status.State) {
	service.save(func(report *status.Report) { report.State = state })
}

// save updates the report. A full disk must not stop the sync.
func (service *Service) save(change func(*status.Report)) {
	if err := service.update(change); err != nil {
		service.config.Log.Failed("status file", err)
	}
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

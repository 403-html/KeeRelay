// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package status_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

func TestAfter(t *testing.T) {
	for _, test := range []struct {
		err       error
		conflicts int
		want      status.State
	}{
		{nil, 0, status.Synced},
		{nil, 1, status.Conflict},
		{replica.ErrLocked, 0, status.Locked},
		{replica.ErrCredentials, 0, status.Locked},
		{replica.ErrUnavailable, 0, status.Offline},
		{replica.ErrBusy, 0, status.Waiting},
		{replica.ErrLocalChanged, 0, status.Waiting},
		{replica.ErrSyncing, 0, status.Pending},
		{vault.ErrStale, 0, status.Pending},
		{replica.ErrMissing, 0, status.Error},
		{replica.ErrCorrupt, 1, status.Error},
		{vault.ErrUnauthorized, 0, status.Error},
		{errors.New("other"), 0, status.Error},
	} {
		err := test.err
		if err != nil {
			err = fmt.Errorf("wrapped: %w", err)
		}
		if got := status.After(err, test.conflicts); got != test.want {
			t.Errorf("After(%v, %d) = %s, want %s", err, test.conflicts, got, test.want)
		}
	}
}

func TestDelay(t *testing.T) {
	for _, test := range []struct {
		state    status.State
		failures int
		live     bool
		want     time.Duration
	}{
		{status.Synced, 0, true, 10 * time.Minute},
		{status.Synced, 0, false, time.Minute},
		{status.Conflict, 0, true, 10 * time.Minute},
		{status.Conflict, 0, false, time.Minute},
		{status.Locked, 1, false, 10 * time.Minute},
		{status.Offline, 1, true, 5 * time.Second},
		{status.Waiting, 2, true, 10 * time.Second},
		{status.Error, 4, false, 40 * time.Second},
		{status.Offline, 100, false, 5 * time.Minute},
		{status.Pending, 0, false, 5 * time.Second},
	} {
		if got := status.Delay(test.state, test.failures, test.live); got != test.want {
			t.Errorf("Delay(%s, %d, %t) = %s, want %s", test.state, test.failures, test.live, got, test.want)
		}
	}
}

func TestReport(t *testing.T) {
	report := status.Report{State: status.Synced, Revision: 2, Checked: time.Unix(1, 0)}
	if got := report.Visible(); got != report {
		t.Errorf("Visible() = %+v, want no change", got)
	}
	later := report
	later.Checked = time.Unix(2, 0)
	if !report.Same(later) {
		t.Error("only the time is different, want the same")
	}
	later.Paused = true
	if report.Same(later) || later.Visible().State != status.Paused {
		t.Errorf("a pause must show: %+v", later.Visible())
	}
	later.State = status.Synchronizing
	if got := later.Visible().State; got != status.Synchronizing {
		t.Errorf("a running sync shows as %s", got)
	}
}

func TestEventDelay(t *testing.T) {
	for state, want := range map[status.State]time.Duration{
		status.Synced: 5 * time.Second, status.Conflict: 5 * time.Second, status.Offline: 5 * time.Second,
		status.Locked: 10 * time.Minute, status.Error: 20 * time.Second, status.Waiting: 20 * time.Second,
	} {
		if got := status.EventDelay(state, 3, true); got != want {
			t.Errorf("EventDelay(%s) = %s, want %s", state, got, want)
		}
	}
}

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

func TestCauseOf(t *testing.T) {
	for _, test := range []struct {
		err  error
		want status.Cause
	}{
		{nil, ""},
		{errors.New("other"), ""},
		{replica.ErrUnavailable, ""},
		{replica.ErrNotLinked, status.CauseSetup},
		{replica.ErrLocked, status.CauseLocked},
		{vault.ErrUnauthorized, status.CauseAccess},
		{replica.ErrOldData, status.CauseRestored},
		{replica.ErrCertificate, status.CauseSafety},
		{replica.ErrFlood, status.CauseSafety},
	} {
		err := test.err
		if err != nil {
			err = fmt.Errorf("wrapped: %w", err)
		}
		if got := status.CauseOf(err); got != test.want {
			t.Errorf("CauseOf(%v) = %q, want %q", err, got, test.want)
		}
	}
}

func TestAttention(t *testing.T) {
	now := time.Unix(1e9, 0)
	ago := func(delay time.Duration) time.Time { return now.Add(-delay) }
	for _, test := range []struct {
		report status.Report
		want   status.Notice
	}{
		{status.Report{State: status.Synced}, ""},
		{status.Report{State: status.Pending, Failing: ago(time.Hour * 48)}, ""},
		{status.Report{State: status.Synchronizing, Failing: ago(time.Hour * 48)}, ""},
		{status.Report{State: status.Paused, Failing: ago(time.Hour * 48), Conflicts: 1}, ""},
		{status.Report{State: status.Conflict}, status.NoticeConflict},
		{status.Report{State: status.Locked}, status.NoticeUnlock},
		{status.Report{State: status.Error, Cause: status.CauseAccess}, status.NoticeAccess},
		{status.Report{State: status.Error, Cause: status.CauseSafety}, status.NoticeSafety},
		{status.Report{State: status.Error, Cause: status.CauseRestored}, status.NoticeSafety},
		{status.Report{State: status.Error, Cause: status.CauseSetup, Failing: ago(time.Hour)}, ""},
		{status.Report{State: status.Error}, ""},
		{status.Report{State: status.Error, Failing: ago(15*time.Minute - 1)}, ""},
		{status.Report{State: status.Error, Failing: ago(15 * time.Minute)}, status.NoticeFailing},
		{status.Report{State: status.Offline, Failing: ago(24*time.Hour - 1)}, ""},
		{status.Report{State: status.Offline, Failing: ago(24 * time.Hour)}, status.NoticeFailing},
		{status.Report{State: status.Waiting, Failing: ago(24 * time.Hour)}, status.NoticeFailing},
	} {
		if got := test.report.Attention(now); got != test.want {
			t.Errorf("Attention(%+v) = %q, want %q", test.report, got, test.want)
		}
	}
}

// TestNotices checks that a routine sync is silent and that a problem
// tells the user one time.
func TestNotices(t *testing.T) {
	var notices status.Notices
	for i, step := range []struct {
		state status.State
		want  status.Notice
	}{
		{status.Synced, ""}, {status.Synchronizing, ""}, {status.Synced, ""},
		{status.Conflict, status.NoticeConflict}, {status.Conflict, ""},
		{status.Pending, ""}, {status.Conflict, ""},
		{status.Locked, status.NoticeUnlock}, {status.Conflict, ""}, {status.Locked, ""},
		{status.Synced, ""}, {status.Conflict, status.NoticeConflict},
	} {
		if got := notices.Next(status.Report{State: step.state}, time.Now()); got != step.want {
			t.Errorf("step %d, %s: %q, want %q", i, step.state, got, step.want)
		}
	}
}

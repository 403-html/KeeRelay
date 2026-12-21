// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package status has the states of the sync daemon, and the rules for
// the time of the next sync.
package status

import (
	"errors"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// State tells the user what the daemon does or waits for.
type State string

// States of the daemon.
const (
	// Synced means that the local and the remote revision match.
	Synced State = "synced"
	// Synchronizing means that a transfer or a merge is in progress.
	Synchronizing State = "synchronizing"
	// Offline means that the server is not available.
	Offline State = "offline"
	// Pending means that a sync starts soon.
	Pending State = "pending"
	// Away means that the database file is not there, for example on a
	// removed drive. The daemon syncs when the file is back.
	Away State = "away"
	// Waiting means that another program uses the database.
	Waiting State = "waiting"
	// Locked means that a merge needs the master password.
	Locked State = "locked"
	// Conflict means that the user must select a version.
	Conflict State = "conflict"
	// Paused means that the user stopped the automatic sync.
	Paused State = "paused"
	// Error means that the sync failed and needs the user.
	Error State = "error"
)

// Delays between two syncs without a change.
const (
	firstDelay = 5 * time.Second
	maxDelay   = 5 * time.Minute
	// PollDelay applies without an event stream.
	PollDelay = time.Minute
	// IdleDelay applies with an event stream. It finds missed events.
	IdleDelay = 10 * time.Minute
)

// Report is the status of the daemon. It has no database content.
type Report struct {
	State State `json:"state"`
	// Message is the last error. It can have text from the server.
	Message  string `json:"message,omitempty"`
	Paused   bool   `json:"paused"`
	Revision uint64 `json:"revision"`
	// Conflicts is the number of conflicts without a choice.
	Conflicts int `json:"conflicts"`
	// Checked is the time of the last complete sync.
	Checked time.Time `json:"checked"`
	// Cause tells what kind of problem the last error is.
	Cause Cause `json:"cause,omitempty"`
	// Failing is the time of the first failure in a row.
	Failing time.Time `json:"failing,omitzero"`
}

// Visible returns the report for the user. A pause hides other states, but
// not a sync that runs now.
func (report Report) Visible() Report {
	if report.Paused && report.State != Synchronizing {
		report.State = Paused
	}
	return report
}

// Same reports if the reports differ only in the time of the last sync.
func (report Report) Same(other Report) bool {
	report.Checked = other.Checked
	return report == other
}

// causes maps the errors of a sync to states. The first match counts,
// and each other error is Error.
var causes = []struct {
	err   error
	state State
}{
	{replica.ErrLocked, Locked},
	{replica.ErrCredentials, Locked},
	{replica.ErrUnavailable, Offline},
	{replica.ErrMissing, Away},
	{replica.ErrBusy, Waiting},
	{replica.ErrLocalChanged, Waiting},
	{replica.ErrSyncing, Pending},
	{vault.ErrStale, Pending},
}

// After returns the state after a sync.
func After(err error, conflicts int) State {
	if err == nil {
		if conflicts > 0 {
			return Conflict
		}
		return Synced
	}
	for _, cause := range causes {
		if errors.Is(err, cause.err) {
			return cause.state
		}
	}
	return Error
}

// Delay returns the time from the last sync to the next sync. failures
// counts the failed syncs in a row. live means an open event stream.
func Delay(state State, failures int, live bool) time.Duration {
	switch state {
	case Synced, Conflict:
		if live {
			return IdleDelay
		}
		return PollDelay
	case Locked:
		// Each attempt downloads the remote database.
		return IdleDelay
	}
	return Backoff(failures, maxDelay)
}

// EventDelay returns the shortest time between two syncs after events of
// the server. After a failure, only the schedule counts.
func EventDelay(state State, failures int, live bool) time.Duration {
	switch state {
	case Synced, Conflict, Offline:
		return firstDelay
	}
	return Delay(state, failures, live)
}

// Backoff returns the delay after a number of failures in a row. It
// doubles after each failure, up to the limit.
func Backoff(failures int, limit time.Duration) time.Duration {
	delay := firstDelay
	for range failures - 1 {
		delay = min(delay+delay, limit)
	}
	return delay
}

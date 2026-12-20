// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"errors"
	"slices"
	"time"
)

// Limits for downloads that nobody checked with the password. The second
// limit finds a server that sends its revisions slowly.
const (
	maxReplaced   = 3
	replaceWindow = 10 * time.Minute
	maxDaily      = 20
	dailyWindow   = 24 * time.Hour
)

// Errors that stop a background sync until the user runs a sync.
var (
	ErrFlood = errors.New("the server sent many revisions in a short time. " +
		"Check the database and then run sync")
	ErrOldLocal  = errors.New("the local database is an old revision. To publish it, run sync")
	ErrSmaller   = errors.New("the local database is much smaller than before. To publish it, run sync")
	ErrCost      = errors.New("the remote database needs much more work to open. To accept it, run sync")
	ErrUnrelated = errors.New("this is another database than at the last sync. To accept it, run sync")
	ErrNotShown  = errors.New("there are conflicts that you did not see yet, run conflicts")
)

// Replacement is a new content for the local database.
type Replacement struct {
	Path string
	// OldSHA is the digest of the data that the caller read before.
	OldSHA string
	Data   []byte
	// Received means that the old data came from the server as it is. Its
	// backup must not push out the backups of other data.
	Received bool
	// WhenIdle refuses to replace a file that a password manager has open.
	WhenIdle bool
}

// Limit stops after too many downloads. The stop stays until Allow.
func (state State) Limit(now time.Time) (State, error) {
	if state.replacedIn(replaceWindow, now) >= maxReplaced || state.replacedIn(dailyWindow, now) >= maxDaily {
		state.Stopped = true
	}
	if state.Stopped {
		return state, ErrFlood
	}
	return state, nil
}

// replacedIn counts the downloads in a time window. A time in the future
// also counts, because the clock can change.
func (state State) replacedIn(window time.Duration, now time.Time) int {
	count := 0
	for _, replaced := range state.Replaced {
		if now.Sub(replaced).Abs() < window {
			count++
		}
	}
	return count
}

// Count records a download for Limit.
func (state State) Count(now time.Time) State {
	times := append(slices.Clone(state.Replaced), now.UTC())
	state.Replaced = times[max(0, len(times)-maxDaily):]
	return state
}

// Allow ends a stop. Use it when the user or the password checks the data.
func (state State) Allow() State {
	state.Replaced, state.Stopped = nil, false
	return state
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"errors"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	start := time.Unix(1000000, 0)
	var state State
	var err error
	for i := range maxReplaced {
		if state, err = state.Limit(start); err != nil {
			t.Fatalf("download %d: %v", i, err)
		}
		state = state.Count(start)
	}
	// The limit also counts after the clock went back.
	for _, now := range []time.Time{start.Add(replaceWindow - 1), start.Add(1 - replaceWindow)} {
		if _, err := state.Limit(now); !errors.Is(err, ErrFlood) {
			t.Errorf("error %v at %s", err, now)
		}
	}
	late := start.Add(replaceWindow)
	if _, err := state.Limit(late); err != nil {
		t.Errorf("error %v after the window", err)
	}
	stopped, _ := state.Limit(start)
	if _, err := stopped.Limit(late); !errors.Is(err, ErrFlood) {
		t.Errorf("error %v, the stop must stay", err)
	}
	if _, err := stopped.Allow().Limit(start); err != nil {
		t.Errorf("error %v after the user allowed it", err)
	}
}

// TestDailyLimit sends one revision each hour.
func TestDailyLimit(t *testing.T) {
	now := time.Unix(1000000, 0)
	var state State
	for i := range maxDaily {
		if _, err := state.Limit(now); err != nil {
			t.Fatalf("download %d: %v", i, err)
		}
		state = state.Count(now)
		now = now.Add(time.Hour)
	}
	if _, err := state.Limit(now); !errors.Is(err, ErrFlood) {
		t.Errorf("error %v", err)
	}
	last := now.Add(dailyWindow)
	if state = state.Count(last); len(state.Replaced) != maxDaily || !state.Replaced[maxDaily-1].Equal(last) {
		t.Errorf("times %v", state.Replaced)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package replica

import (
	"fmt"
	"testing"
)

// wantSeen checks which digests the state remembers.
func wantSeen(t *testing.T, state State, want map[string]bool) {
	t.Helper()
	for sha, seen := range want {
		if state.HasSeen(sha) != seen {
			t.Errorf("digest %q: seen %v, want %v", sha, !seen, seen)
		}
	}
}

func TestLast(t *testing.T) {
	var state State
	if state.Last() != "" {
		t.Fatal("an empty state has data")
	}
	state.Uploading = "first"
	if state.Last() != "first" {
		t.Fatal("the first upload is not the last data")
	}
	if state = state.Advance(Synced{Revision: 1, SHA256: "base"}); state.Last() != "base" {
		t.Fatal("the common ancestor is not the last data")
	}
}

func TestSeen(t *testing.T) {
	var state State
	for i := range maxSeen {
		state.Seen = append(state.Seen, fmt.Sprint(i))
	}
	state = state.Advance(Synced{Revision: 1, SHA256: fmt.Sprint(maxSeen)})
	wantSeen(t, state, map[string]bool{"0": false, "1": true, fmt.Sprint(maxSeen): true, "": false})
	if len(state.Seen) != maxSeen {
		t.Fatalf("%d digests, want %d", len(state.Seen), maxSeen)
	}
	old := state
	state = state.Forget("1")
	wantSeen(t, state, map[string]bool{"1": false, "2": true})
	wantSeen(t, old, map[string]bool{"1": true})
	state = state.Advance(Synced{SHA256: "2"})
	if len(state.Seen) != maxSeen-1 || state.Seen[len(state.Seen)-1] != "2" {
		t.Fatal("a digest is there more than one time")
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"testing"
	"time"

	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

// TestMergeKeepsAFarDate has an expiry date that RFC 3339 cannot have.
func TestMergeKeepsAFarDate(t *testing.T) {
	base := staleBase()
	local, remote := copyDB(t, base), copyDB(t, base)
	want := time.Date(12000, time.March, 1, 12, 0, 0, 0, time.UTC)
	future := titled("future")
	future.Times.ExpiryTime = &wrappers.TimeWrapper{Time: want}
	group := &remote.Content.Root.Groups[0]
	group.Entries = append(group.Entries, future)
	merged := mustMerge(t, base, local, remote)
	for _, entry := range merged.Database.Content.Root.Groups[0].Entries {
		if entry.UUID == future.UUID {
			if got := entry.Times.ExpiryTime.Time; !got.Equal(want) {
				t.Errorf("expiry = %v, want %v", got, want)
			}
			return
		}
	}
	t.Fatal("the merge lost the entry")
}

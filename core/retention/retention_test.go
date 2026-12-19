// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package retention

import (
	"slices"
	"testing"
	"time"
)

// noon returns 12:00 UTC on a day.
func noon(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 12, 0, 0, 0, time.UTC)
}

func snapshots(times ...time.Time) []Snapshot {
	snaps := make([]Snapshot, len(times))
	for i, when := range times {
		snaps[i] = Snapshot{Number: uint64(i + 1), Created: when}
	}
	return snaps
}

func only(apply func(*Policy)) Policy {
	policy := Policy{Location: time.UTC}
	apply(&policy)
	return policy
}

func check(t *testing.T, got, want []uint64) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("expired %v, want %v", got, want)
	}
}

func TestDefault(t *testing.T) {
	want := Policy{Recent: 10, Daily: 7, Weekly: 4, Monthly: 12, Yearly: 3, Location: time.UTC}
	if Default() != want {
		t.Fatalf("Default() = %+v", Default())
	}
}

func TestLatestIsAlwaysKept(t *testing.T) {
	day := noon(2026, time.January, 10)
	snaps := snapshots(day, day, day)
	check(t, Expired(snaps, day, only(func(*Policy) {}), nil), []uint64{1, 2})
}

func TestRecentKeepsTheLastRevisions(t *testing.T) {
	day := noon(2026, time.January, 10)
	snaps := snapshots(day, day, day, day)
	policy := only(func(policy *Policy) { policy.Recent = 2 })
	check(t, Expired(snaps, day, policy, nil), []uint64{1, 2})
}

func TestProtectedRevisionsAreKept(t *testing.T) {
	day := noon(2026, time.January, 10)
	snaps := snapshots(day, day, day)
	check(t, Expired(snaps, day, only(func(*Policy) {}), map[uint64]bool{1: true}), []uint64{2})
}

func TestDailyKeepsTheNewestOfEachDay(t *testing.T) {
	snaps := snapshots(
		noon(2026, time.January, 8),
		noon(2026, time.January, 9).Add(-time.Hour),
		noon(2026, time.January, 9),
		noon(2026, time.January, 10),
	)
	policy := only(func(policy *Policy) { policy.Daily = 2 })
	check(t, Expired(snaps, noon(2026, time.January, 10), policy, nil), []uint64{1, 2})
}

func TestWeeklyStartsOnMonday(t *testing.T) {
	// 2026-01-05 is a Monday.
	snaps := snapshots(
		noon(2026, time.January, 3),
		noon(2026, time.January, 4),
		noon(2026, time.January, 5),
	)
	policy := only(func(policy *Policy) { policy.Weekly = 2 })
	check(t, Expired(snaps, noon(2026, time.January, 5), policy, nil), []uint64{1})
}

func TestMonthlyCrossesTheYear(t *testing.T) {
	snaps := snapshots(
		noon(2025, time.November, 5),
		noon(2025, time.December, 5),
		noon(2026, time.January, 5),
	)
	policy := only(func(policy *Policy) { policy.Monthly = 2 })
	check(t, Expired(snaps, noon(2026, time.January, 10), policy, nil), []uint64{1})
}

func TestMonthlyInOneYear(t *testing.T) {
	snaps := snapshots(noon(2026, time.February, 20), noon(2026, time.March, 1))
	policy := only(func(policy *Policy) { policy.Monthly = 1 })
	check(t, Expired(snaps, noon(2026, time.March, 15), policy, nil), []uint64{1})
}

func TestYearly(t *testing.T) {
	snaps := snapshots(
		noon(2024, time.December, 1),
		noon(2025, time.January, 1),
		noon(2025, time.June, 1),
		noon(2026, time.January, 1),
	)
	policy := only(func(policy *Policy) { policy.Yearly = 2 })
	check(t, Expired(snaps, noon(2026, time.June, 1), policy, nil), []uint64{1, 2})
}

func TestPeriodsUseTheTimeZone(t *testing.T) {
	zone := time.FixedZone("UTC+2", 2*60*60)
	// Both are on 9 January in UTC, but on two days in UTC+2.
	first := time.Date(2026, time.January, 9, 21, 0, 0, 0, time.UTC)
	second := time.Date(2026, time.January, 9, 22, 15, 0, 0, time.UTC)
	policy := Policy{Daily: 2, Location: zone}
	now := second.Add(15 * time.Minute)
	check(t, Expired(snapshots(first, second), now, policy, nil), nil)
	policy.Location = time.UTC
	check(t, Expired(snapshots(first, second), now, policy, nil), []uint64{1})
}

func TestTiersOverlap(t *testing.T) {
	day := noon(2026, time.January, 10)
	snaps := snapshots(day.AddDate(0, 0, -1), day)
	got := Keep(snaps, day, Default())
	if len(got) != 2 || !got[1] || !got[2] {
		t.Fatalf("Keep() = %v", got)
	}
}

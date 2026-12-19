// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package retention selects the revisions that a tiered retention policy
// keeps. It uses the Grandfather-Father-Son (GFS) model and does no I/O.
package retention

import (
	"cmp"
	"slices"
	"time"
)

// Default values of the policy.
const (
	DefaultRecent  = 10
	DefaultDaily   = 7
	DefaultWeekly  = 4
	DefaultMonthly = 12
	DefaultYearly  = 3
)

// Calendar constants for the periods of the tiers.
const (
	secondsPerDay = 24 * 60 * 60
	daysPerWeek   = 7
	monthsPerYear = 12
	mondayOffset  = 3 // 1970-01-01 was a Thursday, 3 days after a Monday.
)

// Policy is a tiered retention policy. Each tier keeps the newest
// snapshot of each of its last periods, for example of the last 7 days.
type Policy struct {
	Recent, Daily, Weekly, Monthly, Yearly int
	// Location is the time zone of the calendar periods.
	Location *time.Location
}

// Default returns the default policy in UTC.
func Default() Policy {
	return Policy{
		Recent: DefaultRecent, Daily: DefaultDaily, Weekly: DefaultWeekly,
		Monthly: DefaultMonthly, Yearly: DefaultYearly, Location: time.UTC,
	}
}

// Snapshot is a revision as the policy sees it.
type Snapshot struct {
	Number  uint64
	Created time.Time
}

// Expired returns the numbers of the snapshots that the policy does not
// keep, in ascending order. It always keeps the latest snapshot and the
// protected snapshots.
func Expired(snaps []Snapshot, now time.Time, policy Policy, protected map[uint64]bool) []uint64 {
	keep := Keep(snaps, now, policy)
	var expired []uint64
	for _, snap := range snaps {
		if !keep[snap.Number] && !protected[snap.Number] {
			expired = append(expired, snap.Number)
		}
	}
	slices.Sort(expired)
	return expired
}

// Keep returns the numbers of the snapshots that the tiers keep.
// Overlapping tiers can keep the same snapshot.
func Keep(snaps []Snapshot, now time.Time, policy Policy) map[uint64]bool {
	sorted := newestFirst(snaps)
	keep := map[uint64]bool{}
	for i, snap := range sorted {
		if i == 0 || i < policy.Recent {
			keep[snap.Number] = true
		}
	}
	for _, tier := range tiers(policy) {
		keepTier(sorted, now, policy.Location, tier, keep)
	}
	return keep
}

// tier is a GFS tier: the count of periods and a function that gives
// the index of the period of a time.
type tier struct {
	count  int
	period func(time.Time) int64
}

func tiers(policy Policy) []tier {
	return []tier{
		{policy.Daily, dayIndex},
		{policy.Weekly, weekIndex},
		{policy.Monthly, monthIndex},
		{policy.Yearly, yearIndex},
	}
}

// keepTier keeps the newest snapshot of each of the last tier.count
// periods. The current period is one of them.
func keepTier(sorted []Snapshot, now time.Time, loc *time.Location, tier tier, keep map[uint64]bool) {
	current := tier.period(now.In(loc))
	seen := map[int64]bool{}
	for _, snap := range sorted {
		period := tier.period(snap.Created.In(loc))
		if current-period >= int64(tier.count) || seen[period] {
			continue
		}
		seen[period] = true
		keep[snap.Number] = true
	}
}

func newestFirst(snaps []Snapshot) []Snapshot {
	sorted := slices.Clone(snaps)
	slices.SortFunc(sorted, func(left, right Snapshot) int {
		return cmp.Compare(right.Number, left.Number)
	})
	return sorted
}

// dayIndex counts the calendar days since 1970-01-01 in the time zone
// of the time.
func dayIndex(when time.Time) int64 {
	year, month, day := when.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay
}

// weekIndex counts the weeks that start on a Monday, as in ISO 8601.
func weekIndex(when time.Time) int64 {
	return (dayIndex(when) + mondayOffset) / daysPerWeek
}

func monthIndex(when time.Time) int64 {
	return int64(when.Year())*monthsPerYear + int64(when.Month())
}

func yearIndex(when time.Time) int64 {
	return int64(when.Year())
}

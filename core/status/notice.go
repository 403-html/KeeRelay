// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package status

import "time"

// Notice is a reason to interrupt the user. There is no notice for a
// routine sync.
type Notice string

// Notices for the user.
const (
	NoticeConflict Notice = "conflict"
	NoticeUnlock   Notice = "unlock"
	NoticeAccess   Notice = "access"
	NoticeSafety   Notice = "safety"
	// NoticeFailing means that there was no complete sync for a long time.
	NoticeFailing Notice = "failing"
	// NoticeRestored means that a restoration is complete.
	NoticeRestored Notice = "restored"
)

// Times without a complete sync before a notice. A laptop away from home
// and an open password manager are normal for some hours.
const (
	errorPatience  = 15 * time.Minute
	normalPatience = 24 * time.Hour
)

var patience = map[State]time.Duration{
	Error: errorPatience, Offline: normalPatience, Waiting: normalPatience,
}

var causeNotices = map[Cause]Notice{
	CauseAccess: NoticeAccess, CauseRestored: NoticeSafety, CauseSafety: NoticeSafety,
}

// Attention returns the reason why the daemon needs the user now. It is
// empty if the daemon does not need the user.
func (report Report) Attention(now time.Time) Notice {
	switch report.State {
	case Conflict:
		return NoticeConflict
	case Locked:
		return NoticeUnlock
	}
	limit, limited := patience[report.State]
	if !limited || report.Cause == CauseSetup {
		return ""
	}
	if notice := causeNotices[report.Cause]; notice != "" {
		return notice
	}
	if !report.Failing.IsZero() && now.Sub(report.Failing) >= limit {
		return NoticeFailing
	}
	return ""
}

// Notices tells each notice one time. It starts again after a complete
// sync.
type Notices struct{ told map[Notice]bool }

// Next returns a new notice, or an empty notice.
func (notices *Notices) Next(report Report, now time.Time) Notice {
	if report.State == Synced {
		notices.told = nil
	}
	notice := report.Attention(now)
	if notice == "" || notices.told[notice] {
		return ""
	}
	if notices.told == nil {
		notices.told = map[Notice]bool{}
	}
	notices.told[notice] = true
	return notice
}

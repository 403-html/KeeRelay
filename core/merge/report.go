// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

// ReportVersion is the version of the report format.
const ReportVersion = 1

// Report is the merge report. It has UUIDs and operations only.
// It never has titles, user names, passwords, notes or attachments.
type Report struct {
	Version   int        `json:"version"`
	Sides     Labels     `json:"sides"`
	PlanHash  string     `json:"plan_hash"`
	Summary   Summary    `json:"summary"`
	Changes   []Change   `json:"changes"`
	Conflicts []Conflict `json:"conflicts"`
}

// Summary counts the changes and conflicts in a report.
type Summary struct {
	Added      int `json:"added"`
	Modified   int `json:"modified"`
	Deleted    int `json:"deleted"`
	Moved      int `json:"moved"`
	Conflicts  int `json:"conflicts"`
	Unresolved int `json:"unresolved"`
}

// NewReport makes the report for a plan.
func NewReport(plan Plan, labels Labels) Report {
	report := Report{
		Version:   ReportVersion,
		Sides:     withDefaults(labels),
		PlanHash:  hashJSON(plan),
		Changes:   plan.Changes,
		Conflicts: plan.Conflicts,
	}
	for _, change := range plan.Changes {
		switch change.Operation {
		case OpAdd:
			report.Summary.Added++
		case OpModify:
			report.Summary.Modified++
		case OpDelete:
			report.Summary.Deleted++
		case OpMove:
			report.Summary.Moved++
		}
	}
	report.Summary.Conflicts = len(plan.Conflicts)
	report.Summary.Unresolved = plan.Unresolved()
	return report
}

func withDefaults(labels Labels) Labels {
	if labels.Base == "" {
		labels.Base = string(Base)
	}
	if labels.Local == "" {
		labels.Local = string(Local)
	}
	if labels.Remote == "" {
		labels.Remote = string(Remote)
	}
	return labels
}

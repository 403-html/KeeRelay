// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

// noticeTexts have no data of the user, because other programs can keep
// the notifications.
var noticeTexts = map[status.Notice]string{
	status.NoticeConflict: "Two devices changed the same data. Open the KeeRelay menu to select a version.",
	status.NoticeUnlock:   "A merge needs the master password. Open the KeeRelay menu to unlock.",
	status.NoticeAccess:   "The server does not accept this device. Open the KeeRelay menu to connect again.",
	status.NoticeSafety:   "KeeRelay stopped the sync to protect your database. The diagnostics show the reason.",
	status.NoticeFailing:  "There was no complete sync for a long time. The diagnostics show the reason.",
	status.NoticeRestored: "The old revision is back on the server and on this device.",
}

// NoticeText returns the text of a notification.
func NoticeText(notice status.Notice) string { return noticeTexts[notice] }

var kindTexts = map[merge.ConflictKind]string{
	merge.ModifyModify: "Both sides changed it.",
	merge.DeleteModify: "One side deleted it. The other side changed it.",
	merge.AddAdd:       "Both sides added it with different content.",
	merge.MoveMove:     "Both sides moved it, or the moves make a loop.",
}

// Conflict is one conflict for the user. It has database content, so only
// show it to the user, and never in the arguments of a process.
type Conflict struct {
	// Title is for example "Conflict 1 of 3".
	Title string
	// Object is for example "entry". Name is safe to show. It is empty
	// if the title is a protected field.
	Object, Name string
	HiddenName   bool
	// Kind explains the conflict in one sentence. Note tells what the
	// choice does with the other version.
	Kind, Note    string
	Local, Remote Side
	Fields        []Change
}

// Side is one version of a conflicting object.
type Side struct {
	Deleted bool
	// Group and Modified are safe to show. Modified can be empty.
	Group, Modified string
}

// Change is one field that the two versions disagree on.
type Change struct {
	Name          string
	Local, Remote Cell
}

// Cell is the value of a field on one side. Text is safe to show.
type Cell struct {
	Text string
	// Hidden is a protected value. Missing is a field that is not there.
	Hidden, Missing bool
}

// ConflictView turns a conflict into a view for the user. Each text is safe to
// show: control characters are escapes, for example \u202e.
func ConflictView(item merge.Comparison, zone *time.Location) Conflict {
	named := item.Local
	if !item.Local.Exists {
		named = item.Remote
	}
	review := Conflict{
		Object: string(item.Conflict.Object), Kind: kindTexts[item.Conflict.Kind], HiddenName: named.SecretName,
		Local: side(item.Local, zone), Remote: side(item.Remote, zone),
		Note: "If you select the deletion, the database does not keep the other version.",
	}
	if !named.SecretName {
		review.Name = Plain(named.Name)
	}
	if item.Local.Exists && item.Remote.Exists {
		review.Note = "The other version goes into the history."
	}
	for _, field := range item.Fields {
		review.Fields = append(review.Fields, Change{Name: Plain(field.Name), Local: cell(field.Local), Remote: cell(field.Remote)})
	}
	return review
}

// Text shows both versions in plain text, for a dialog without layout.
func (review Conflict) Text() string {
	var out strings.Builder
	name := `"` + review.Name + `"`
	if review.HiddenName {
		name = "(hidden title)"
	}
	_, _ = fmt.Fprintf(&out, "%s %s\n%s\n\n", review.Object, name, review.Kind)
	_, _ = fmt.Fprintf(&out, "This device:  %s\n", review.Local.Text())
	_, _ = fmt.Fprintf(&out, "Server:       %s\n", review.Remote.Text())
	for _, field := range review.Fields {
		_, _ = fmt.Fprintf(&out, "\n%s\n  This device:  %s\n  Server:       %s\n",
			field.Name, field.Local.Quoted(), field.Remote.Quoted())
	}
	return out.String() + "\n" + review.Note + "\n"
}

// Text describes the version in one line.
func (side Side) Text() string {
	if side.Deleted {
		return "deleted"
	}
	text := fmt.Sprintf("in %q", side.Group)
	if side.Modified != "" {
		text += ", modified " + side.Modified
	}
	return text
}

// Quoted shows the value in quotes, so that it differs from "(none)".
func (cell Cell) Quoted() string {
	switch {
	case cell.Missing:
		return "(none)"
	case cell.Hidden:
		return "(hidden)"
	}
	return `"` + cell.Text + `"`
}

func side(version merge.Version, zone *time.Location) Side {
	if !version.Exists {
		return Side{Deleted: true}
	}
	shown := Side{Group: Plain(version.Group)}
	if !version.Modified.IsZero() {
		shown.Modified = version.Modified.In(zone).Format(minutes)
	}
	return shown
}

// cell never has the text of a protected value.
func cell(value merge.Value) Cell {
	switch {
	case !value.Exists:
		return Cell{Missing: true}
	case value.Secret:
		return Cell{Hidden: true}
	}
	return Cell{Text: Plain(value.Text)}
}

// Plain escapes each character that is not printable, for example a
// direction mark. So a text cannot look like another text.
func Plain(text string) string {
	var out strings.Builder
	for _, char := range text {
		if strconv.IsPrint(char) {
			out.WriteRune(char)
			continue
		}
		quoted := strconv.QuoteRune(char)
		out.WriteString(quoted[1 : len(quoted)-1])
	}
	return out.String()
}

// Row is one line of a list with the key of its object.
type Row[key any] struct {
	Key key
	Line
}

// RevisionRows lists the revisions that the user can restore. The newest
// one is first. The latest revision is not there.
func RevisionRows(revs []vault.Revision, zone *time.Location) []Row[vault.Revision] {
	latest, _ := vault.Latest(revs)
	var rows []Row[vault.Revision]
	for _, rev := range revs {
		if rev.Number == latest.Number {
			continue
		}
		maker := "another device"
		if rev.Mine {
			maker = "this device"
		}
		parts := []string{rev.Created.In(zone).Format(minutes), maker, size(rev.Size)}
		if rev.RestoredFrom > 0 {
			parts = append(parts, fmt.Sprintf("restored from %d", rev.RestoredFrom))
		}
		line := Line{Title: fmt.Sprintf("Revision %d", rev.Number), Detail: strings.Join(parts, " · ")}
		rows = append(rows, Row[vault.Revision]{rev, line})
	}
	slices.SortFunc(rows, func(left, right Row[vault.Revision]) int {
		return cmp.Compare(right.Key.Number, left.Key.Number)
	})
	return rows
}

const kilobyte = 1024

func size(bytes int64) string { return fmt.Sprintf("%d KB", (bytes+kilobyte-1)/kilobyte) }

// Facts describe the daemon. health is nil without a daemon. others is
// nil if the server does not tell the number of other devices.
func (view View) Facts(health *status.Health, others *int, now time.Time) []Fact {
	var facts []Fact
	add := func(name, value string) {
		if value = Plain(strings.Join(strings.Fields(value), " ")); value != "" {
			facts = append(facts, Fact{name, value})
		}
	}
	add("Daemon", view.look().name)
	add("Problem", view.Problem)
	add("Version", view.Version)
	if health == nil {
		add("Database", view.Database)
		return facts
	}
	if health.Version != view.Version {
		add("Daemon version", cmp.Or(health.Version, "older")+". Restart the daemon and the tray icon.")
	}
	report := view.Report
	add("Reason", report.Message)
	if !report.Failing.IsZero() {
		add("Failing since", clock(report.Failing, now))
	}
	add("Last sync", clock(report.Checked, now))
	add("Revision", fmt.Sprint(report.Revision))
	add("Conflicts", fmt.Sprint(report.Conflicts))
	add("Server events", choose(health.Live, "connected", "not connected"))
	add("Password", choose(health.Unlocked, "in the memory of the daemon", "not in memory"))
	add("Server", health.Server)
	add("Device", health.DeviceName+" "+health.DeviceID)
	if others != nil {
		add("Other devices", fmt.Sprint(*others))
	}
	add("Database", health.Database)
	add("Settings file", health.ConfigFile)
	add("Process", fmt.Sprintf("%d, started %s", health.Process, clock(health.Started, now)))
	return facts
}

// FactsText shows the facts in lines, for example to copy them.
func FactsText(facts []Fact) string {
	var out strings.Builder
	for _, fact := range facts {
		_, _ = fmt.Fprintf(&out, "%-14s %s\n", fact.Name+":", fact.Value)
	}
	return out.String()
}

func choose(first bool, yes, other string) string {
	if first {
		return yes
	}
	return other
}

// RemoveText asks before the removal of a copy.
func RemoveText(name string) string {
	return fmt.Sprintf("Remove the copy %q?\n\nThe server revokes it, and this computer forgets its settings. "+
		"The database file stays.", name)
}

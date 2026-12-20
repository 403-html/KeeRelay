// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"cmp"
	"fmt"
	"slices"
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

// ConflictText shows both versions of a conflict. It has database content,
// so only show it to the user.
func ConflictText(item merge.Comparison, zone *time.Location) string {
	var out strings.Builder
	named := item.Local
	if !item.Local.Exists {
		named = item.Remote
	}
	_, _ = fmt.Fprintf(&out, "%s %s\n%s\n\n", item.Conflict.Object, nameText(named), kindTexts[item.Conflict.Kind])
	_, _ = fmt.Fprintf(&out, "This device:  %s\n", versionText(item.Local, zone))
	_, _ = fmt.Fprintf(&out, "Server:       %s\n", versionText(item.Remote, zone))
	for _, field := range item.Fields {
		_, _ = fmt.Fprintf(&out, "\n%s\n  This device:  %s\n  Server:       %s\n",
			unquoted(field.Name), valueText(field.Local), valueText(field.Remote))
	}
	if item.Local.Exists && item.Remote.Exists {
		return out.String() + "\nThe other version goes into the history.\n"
	}
	return out.String() + "\nIf you select the deletion, the database does not keep the other version.\n"
}

func nameText(version merge.Version) string {
	if version.SecretName {
		return "(hidden title)"
	}
	return fmt.Sprintf("%q", version.Name)
}

func versionText(version merge.Version, zone *time.Location) string {
	if !version.Exists {
		return "deleted"
	}
	text := fmt.Sprintf("in %q", version.Group)
	if !version.Modified.IsZero() {
		text += ", modified " + version.Modified.In(zone).Format(minutes)
	}
	return text
}

// valueText hides a secret. The quotes show control characters as text.
func valueText(value merge.Value) string {
	switch {
	case !value.Exists:
		return "(none)"
	case value.Secret:
		return "(hidden)"
	}
	return fmt.Sprintf("%q", value.Text)
}

func unquoted(name string) string {
	quoted := fmt.Sprintf("%q", name)
	return quoted[1 : len(quoted)-1]
}

// Row is one line of a list with the key of its object.
type Row[key any] struct {
	Key  key
	Text string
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
		text := fmt.Sprintf("%d   %s   %s   %s", rev.Number, rev.Created.In(zone).Format(minutes), maker, size(rev.Size))
		if rev.RestoredFrom > 0 {
			text += fmt.Sprintf("   restored from %d", rev.RestoredFrom)
		}
		rows = append(rows, Row[vault.Revision]{rev, text})
	}
	slices.SortFunc(rows, func(left, right Row[vault.Revision]) int {
		return cmp.Compare(right.Key.Number, left.Key.Number)
	})
	return rows
}

const kilobyte = 1024

func size(bytes int64) string { return fmt.Sprintf("%d KB", (bytes+kilobyte-1)/kilobyte) }

// DeviceRows lists the active devices. A row starts with the ID, because a
// name can look like an option of the program that shows the list.
func DeviceRows(devices []vault.Device, self string, zone *time.Location) []Row[vault.Device] {
	var rows []Row[vault.Device]
	for _, device := range devices {
		if !device.Active() {
			continue
		}
		text := fmt.Sprintf("%s   %s   added %s   at revision %d", device.DeviceID,
			unquoted(device.Name), device.Created.In(zone).Format(time.DateOnly), device.Base)
		if device.DeviceID == self {
			text += "   this device"
		}
		rows = append(rows, Row[vault.Device]{device, text})
	}
	return rows
}

// DiagnosticsText describes the daemon. health is nil without a daemon.
func (view View) DiagnosticsText(health *status.Health, now time.Time) string {
	var out strings.Builder
	line := func(name, value string) {
		if value != "" {
			_, _ = fmt.Fprintf(&out, "%-14s %s\n", name+":", strings.Join(strings.Fields(value), " "))
		}
	}
	line("Daemon", view.look().name)
	line("Problem", view.Problem)
	if health == nil {
		line("Database", view.Database)
		return out.String()
	}
	report := view.Report
	line("Reason", report.Message)
	if !report.Failing.IsZero() {
		line("Failing since", clock(report.Failing, now))
	}
	line("Last sync", clock(report.Checked, now))
	line("Revision", fmt.Sprint(report.Revision))
	line("Conflicts", fmt.Sprint(report.Conflicts))
	line("Server events", choose(health.Live, "connected", "not connected"))
	line("Password", choose(health.Unlocked, "in the memory of the daemon", "not in memory"))
	line("Server", health.Server)
	line("Device", strings.TrimSpace(unquoted(health.DeviceName)+" "+health.DeviceID))
	line("Database", health.Database)
	line("Settings file", health.ConfigFile)
	line("Process", fmt.Sprintf("%d, started %s", health.Process, clock(health.Started, now)))
	return out.String()
}

func choose(first bool, yes, other string) string {
	if first {
		return yes
	}
	return other
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray_test

import (
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// find returns the first item with an action.
func find(items []tray.Item, action tray.Action) tray.Item {
	for _, item := range items {
		if item.Action == action {
			return item
		}
		if child := find(item.Items, action); child.Action == action {
			return child
		}
	}
	return tray.Item{}
}

func TestStates(t *testing.T) {
	for _, test := range []struct {
		report             status.Report
		icon               tray.Icon
		title, detail, fix string
		remedy             tray.Remedy
	}{
		{status.Report{State: status.Synced, Revision: 42, Checked: now.Add(-time.Hour)},
			tray.IconSynced, "✓  Synced", "Revision 42, checked 11:00", "", tray.None},
		{status.Report{State: status.Synchronizing}, tray.IconSyncing, "↻  Synchronizing", "Looking for changes", "", tray.None},
		{status.Report{State: status.Offline, Failing: now.Add(-24 * time.Hour)},
			tray.IconOffline, "–  Offline", "No connection since 2026-12-19 12:00", "", tray.None},
		{status.Report{State: status.Waiting}, tray.IconWaiting, "…  Waiting", "Another program uses the database", "", tray.None},
		{status.Report{State: status.Conflict, Conflicts: 1},
			tray.IconConflict, "!  Conflict", "Both sides changed the same data", "Review 1 conflict…", tray.Review},
		{status.Report{State: status.Offline, Conflicts: 2},
			tray.IconOffline, "–  Offline", "No connection since never", "Review 2 conflicts…", tray.Review},
		{status.Report{State: status.Locked}, tray.IconLocked, "⚿  Locked", "A merge needs the master password", "Unlock…", tray.Unlock},
		{status.Report{State: status.Paused, Paused: true}, tray.IconPaused, "‖  Paused", "The automatic sync is off", "", tray.None},
		{status.Report{State: status.Paused, Paused: true, Cause: status.CauseLocked, Message: "no password"},
			tray.IconPaused, "‖  Paused", "no password", "Unlock…", tray.Unlock},
		{status.Report{State: status.Error, Message: "one\ntwo"}, tray.IconError, "✕  Error", "one two", "", tray.None},
		{status.Report{State: status.Error, Cause: status.CauseSetup}, tray.IconError, "✕  Error", "", "Set up this device…", tray.Connect},
		{status.Report{State: status.Error, Cause: status.CauseAccess}, tray.IconError, "✕  Error", "", "Connect again…", tray.Connect},
		{status.Report{State: status.Error, Cause: status.CauseRestored},
			tray.IconError, "✕  Error", "", "Accept the restored revision…", tray.Accept},
		{status.Report{State: "new"}, tray.IconError, "✕  Error", "Looking for changes", "", tray.None},
	} {
		view := tray.View{Running: true, Report: test.report}
		menu := view.Menu(now)
		fix := find(menu.Items, tray.Fix)
		if menu.Icon != test.icon || menu.Items[0].Title != test.title || menu.Items[1].Title != test.detail && test.detail != "" {
			t.Errorf("%s: icon %s, title %q, detail %q", test.report.State, menu.Icon, menu.Items[0].Title, menu.Items[1].Title)
		}
		if view.Remedy() != test.remedy || fix.Hidden != (test.fix == "") || !fix.Hidden && fix.Title != test.fix {
			t.Errorf("%s: remedy %q, item %+v", test.report.State, view.Remedy(), fix)
		}
	}
}

// TestSameShape checks that each menu has the same items. The menu in the
// tray changes the items, but it cannot add new ones.
func TestSameShape(t *testing.T) {
	var shape func(items []tray.Item) string
	shape = func(items []tray.Item) string {
		text := ""
		for _, item := range items {
			kind := string(item.Action)
			if item.Title == "" {
				kind = "separator"
			}
			text += kind + "(" + shape(item.Items) + ") "
		}
		return text
	}
	want := shape(tray.View{}.Menu(now).Items)
	for _, view := range []tray.View{
		{Problem: "another version"}, {Running: true, Report: status.Report{State: status.Error}},
		{Running: true, Report: status.Report{State: status.Paused, Paused: true}, LoginHidden: true},
	} {
		if got := shape(view.Menu(now).Items); got != want {
			t.Errorf("items %s\nwant  %s", got, want)
		}
	}
}

func TestWithoutADaemon(t *testing.T) {
	menu := tray.View{Database: "/vault.kdbx"}.Menu(now)
	if menu.Icon != tray.IconStopped || find(menu.Items, tray.Fix).Title != "Start the daemon" {
		t.Errorf("menu %+v", menu)
	}
	if !find(menu.Items, tray.Sync).Disabled || !find(menu.Items, tray.Devices).Disabled {
		t.Error("the menu offers commands without a daemon")
	}
	if find(menu.Items, tray.Open).Disabled {
		t.Error("the user can open the database without a daemon")
	}
	if got := (tray.View{Problem: "<img>"}).Menu(now).Tooltip; got != "KeeRelay: Error" {
		t.Errorf("tooltip %q", got)
	}
	problem := tray.View{Problem: strings.Repeat("ż", 80)}.Menu(now)
	if got := []rune(problem.Items[1].Title); problem.Icon != tray.IconError || len(got) != 60 || got[59] != '…' {
		t.Errorf("a long problem has %d characters", len(got))
	}
}

func TestAutomaticSync(t *testing.T) {
	for _, test := range []struct {
		view    tray.View
		checked bool
	}{
		{tray.View{}, false},
		{tray.View{Running: true}, true},
		{tray.View{Running: true, Report: status.Report{State: status.Paused, Paused: true}}, false},
	} {
		if got := find(test.view.Menu(now).Items, tray.Pause); !got.Checkbox || got.Checked != test.checked {
			t.Errorf("item %+v, want checked %t", got, test.checked)
		}
		if got := find(test.view.Menu(now).Items, tray.Sync); got.Disabled == test.view.Running {
			t.Errorf("item %+v", got)
		}
	}
}

func TestConflictText(t *testing.T) {
	item := merge.Comparison{
		Conflict: merge.Conflict{Object: merge.ObjEntry, Kind: merge.ModifyModify},
		Local:    merge.Version{Exists: true, Name: "Git\u202eHub", Group: "Work", Modified: now},
		Remote:   merge.Version{Exists: true, Name: "GitHub", Group: "Work"},
		Fields: []merge.FieldPair{
			{Name: "Password", Local: merge.Value{Exists: true, Secret: true, Text: "leak"}, Remote: merge.Value{}},
			{Name: "URL", Local: merge.Value{Exists: true, Text: "one"}, Remote: merge.Value{Exists: true, Text: "two"}},
		},
	}
	want := `entry "Git\u202eHub"
Both sides changed it.

This device:  in "Work", modified 2026-12-20 12:00
Server:       in "Work"

Password
  This device:  (hidden)
  Server:       (none)

URL
  This device:  "one"
  Server:       "two"

The other version goes into the history.
`
	if got := tray.ConflictText(item, time.UTC); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	item.Local.SecretName = true
	if got := tray.ConflictText(item, time.UTC); !strings.HasPrefix(got, "entry (hidden title)\n") {
		t.Errorf("text of a protected title:\n%s", got)
	}
	item.Local = merge.Version{}
	if got := tray.ConflictText(item, time.UTC); !strings.HasPrefix(got, `entry "GitHub"`) || !strings.Contains(got, "This device:  deleted") ||
		!strings.Contains(got, "does not keep the other version") {
		t.Errorf("text of a deletion:\n%s", got)
	}
}

func TestRows(t *testing.T) {
	revs := []vault.Revision{
		{Number: 1, Created: now, Size: 1024, Mine: true}, {Number: 3, Created: now},
		{Number: 2, Created: now, Size: 1025, RestoredFrom: 1},
	}
	rows := tray.RevisionRows(revs, time.UTC)
	if len(rows) != 2 || rows[0].Key.Number != 2 || rows[0].Text != "2   2026-12-20 12:00   another device   2 KB   restored from 1" ||
		rows[1].Text != "1   2026-12-20 12:00   this device   1 KB" {
		t.Errorf("rows %+v", rows)
	}
	devices := tray.DeviceRows([]vault.Device{
		{DeviceID: "aa", Name: "old", Revoked: &now}, {DeviceID: "bb", Name: "lap\u202etop", Created: now, Base: 4},
	}, "bb", time.UTC)
	if len(devices) != 1 || devices[0].Text != `bb   lap\u202etop   added 2026-12-20   at revision 4   this device` {
		t.Errorf("devices %+v", devices)
	}
}

func TestDiagnostics(t *testing.T) {
	view := tray.View{Running: true, Report: status.Report{
		State: status.Error, Message: "line one\nServer: evil", Failing: now, Revision: 4,
	}}
	text := view.DiagnosticsText(&status.Health{Live: true, Server: "https://one", Process: 12, Started: now}, now)
	for _, line := range []string{
		"Daemon:        Error", "Reason:        line one Server: evil", "Failing since: 12:00", "Last sync:     never",
		"Server events: connected", "Password:      not in memory", "Server:        https://one",
	} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("there is no line %q in:\n%s", line, text)
		}
	}
	if got := (tray.View{Database: "/vault"}).DiagnosticsText(nil, now); !strings.Contains(got, "Not running") {
		t.Errorf("text %q", got)
	}
}

func TestEachNoticeHasAText(t *testing.T) {
	for _, notice := range []status.Notice{
		status.NoticeConflict, status.NoticeUnlock, status.NoticeAccess,
		status.NoticeSafety, status.NoticeFailing, status.NoticeRestored,
	} {
		if tray.NoticeText(notice) == "" {
			t.Errorf("there is no text for %s", notice)
		}
	}
}

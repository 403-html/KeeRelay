// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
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
		report     status.Report
		icon       tray.Icon
		title, fix string
		remedy     tray.Remedy
	}{
		{status.Report{State: status.Synced, Revision: 42, Checked: now.Add(-time.Hour)},
			tray.IconSynced, "Synced · checked 11:00", "", tray.None},
		{status.Report{State: status.Synchronizing}, tray.IconSyncing, "Syncing…", "", tray.None},
		{status.Report{State: status.Pending}, tray.IconSyncing, "Syncing…", "", tray.None},
		{status.Report{State: status.Offline, Failing: now.Add(-24 * time.Hour)},
			tray.IconOffline, "Offline · since 2026-12-19 12:00", "", tray.None},
		{status.Report{State: status.Waiting}, tray.IconWaiting, "Waiting · another program uses the database", "", tray.None},
		{status.Report{State: status.Away}, tray.IconOffline, "File not there", "", tray.None},
		{status.Report{State: status.Conflict, Conflicts: 1}, tray.IconConflict, "Conflict", "Review 1 conflict…", tray.Review},
		{status.Report{State: status.Offline, Conflicts: 2},
			tray.IconOffline, "Offline · since never", "Review 2 conflicts…", tray.Review},
		{status.Report{State: status.Locked}, tray.IconLocked, "Locked", "Unlock…", tray.Unlock},
		{status.Report{State: status.Paused, Paused: true}, tray.IconPaused, "Paused", "", tray.None},
		{status.Report{State: status.Paused, Paused: true, Cause: status.CauseLocked, Message: "no password"},
			tray.IconPaused, "Paused · no password", "Unlock…", tray.Unlock},
		{status.Report{State: status.Error, Message: "one\ntwo"}, tray.IconError, "Error · one two", "", tray.None},
		{status.Report{State: status.Error, Cause: status.CauseSetup, Message: "run init"},
			tray.IconOffline, "Not set up", "Set up this device…", tray.Connect},
		{status.Report{State: status.Paused, Paused: true, Cause: status.CauseSetup},
			tray.IconOffline, "Not set up", "Set up this device…", tray.Connect},
		{status.Report{State: status.Error, Cause: status.CauseAccess}, tray.IconError, "Error", "Connect again…", tray.Connect},
		{status.Report{State: status.Error, Cause: status.CauseRestored},
			tray.IconError, "Error", "Accept the restored revision…", tray.Accept},
		{status.Report{State: "new"}, tray.IconError, "Error", "", tray.None},
	} {
		view := tray.View{Running: true, Report: test.report}
		menu := view.Menu(now)
		fix := find(menu.Items, tray.Fix)
		if menu.Icon != test.icon || menu.Items[0].Title != test.title {
			t.Errorf("%s: icon %s, title %q", test.report.State, menu.Icon, menu.Items[0].Title)
		}
		if view.Remedy() != test.remedy || fix.Hidden != (test.fix == "") || !fix.Hidden && fix.Title != test.fix {
			t.Errorf("%s: remedy %q, item %+v", test.report.State, view.Remedy(), fix)
		}
	}
}

// TestStarting shows a sync from the click until the daemon reports.
func TestStarting(t *testing.T) {
	for _, test := range []struct {
		view tray.View
		icon tray.Icon
	}{
		{tray.View{Running: true, Starting: true, Report: status.Report{State: status.Synced}}, tray.IconSyncing},
		{tray.View{Running: true, Starting: true, Report: status.Report{State: status.Paused, Paused: true}}, tray.IconSyncing},
		{tray.View{Running: true, Report: status.Report{State: status.Synchronizing}}, tray.IconSyncing},
		{tray.View{Starting: true}, tray.IconStopped},
		{tray.View{Running: true, Starting: true, Report: status.Report{State: status.Error, Cause: status.CauseSetup}}, tray.IconOffline},
	} {
		menu := test.view.Menu(now)
		sync := find(menu.Items, tray.Sync)
		busy := test.icon == tray.IconSyncing
		if menu.Icon != test.icon || busy && menu.Items[0].Title != "Syncing…" || !sync.Disabled || sync.Title != "Sync now" {
			t.Errorf("%+v: icon %s, title %q, item %+v", test.view, menu.Icon, menu.Items[0].Title, sync)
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
	if !find(menu.Items, tray.Sync).Disabled || !find(menu.Items, tray.History).Disabled {
		t.Error("the menu offers commands without a daemon")
	}
	if find(menu.Items, tray.Open).Disabled {
		t.Error("the user can open the database without a daemon")
	}
	if got := (tray.View{Problem: "<img>"}).Menu(now).Tooltip; got != "KeeRelay: Error" {
		t.Errorf("tooltip %q", got)
	}
	problem := tray.View{Problem: strings.Repeat("ż", 80)}.Menu(now)
	if got := []rune(problem.Items[0].Title); problem.Icon != tray.IconError || len(got) != 56 || got[55] != '…' {
		t.Errorf("a long problem has %d characters", len(got))
	}
}

// TestNotSetUp shows one way to set up the device, and no commands that
// need a server.
func TestNotSetUp(t *testing.T) {
	setup := tray.View{Running: true, Report: status.Report{State: status.Error, Cause: status.CauseSetup}}.Menu(now)
	access := tray.View{Running: true, Report: status.Report{State: status.Error, Cause: status.CauseAccess}}.Menu(now)
	if !find(setup.Items, tray.Server).Hidden || find(access.Items, tray.Server).Hidden {
		t.Error("the settings do not hide only the second way to set up")
	}
	for _, action := range []tray.Action{tray.Sync, tray.Pause, tray.History, tray.Lock} {
		if !find(setup.Items, action).Disabled || find(access.Items, action).Disabled {
			t.Errorf("%s: disabled %t", action, find(setup.Items, action).Disabled)
		}
	}
	if setup.Tooltip != "KeeRelay: Not set up" {
		t.Errorf("tooltip %q", setup.Tooltip)
	}
}

// TestSettingsOfANewDevice hides the settings that need a server.
func TestSettingsOfANewDevice(t *testing.T) {
	setup := tray.View{Running: true, Report: status.Report{State: status.Error, Cause: status.CauseSetup}}.Menu(now)
	access := tray.View{Running: true, Report: status.Report{State: status.Error, Cause: status.CauseAccess}}.Menu(now)
	for _, action := range []tray.Action{tray.ConfigFile, tray.Lock, tray.AddCopy} {
		if !find(setup.Items, action).Hidden || find(access.Items, action).Hidden {
			t.Errorf("%s: hidden %t", action, find(setup.Items, action).Hidden)
		}
	}
	// Settings is the item before Quit.
	settings := setup.Items[len(setup.Items)-2].Items
	if first := settings[0]; !first.Hidden || settings[6].Action != tray.Diagnostics || settings[7].Title != "" {
		t.Errorf("settings %+v", settings)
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
	if got := tray.ConflictView(item, time.UTC).Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	item.Local.SecretName = true
	if got := tray.ConflictView(item, time.UTC).Text(); !strings.HasPrefix(got, "entry (hidden title)\n") {
		t.Errorf("text of a protected title:\n%s", got)
	}
	item.Local = merge.Version{}
	if got := tray.ConflictView(item, time.UTC).Text(); !strings.HasPrefix(got, `entry "GitHub"`) || !strings.Contains(got, "This device:  deleted") ||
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
	if len(rows) != 2 || rows[0].Key.Number != 2 || rows[0].Line != (tray.Line{Title: "Revision 2", Detail: "2026-12-20 12:00 · another device · 2 KB · restored from 1"}) ||
		rows[1].Detail != "2026-12-20 12:00 · this device · 1 KB" {
		t.Errorf("rows %+v", rows)
	}
}

func TestDiagnostics(t *testing.T) {
	view := tray.View{Running: true, Report: status.Report{
		State: status.Error, Message: "line one\nServer: evil", Failing: now, Revision: 4,
	}}
	two := 2
	text := tray.FactsText(view.Facts(&status.Health{Live: true, Server: "https://one", Process: 12, Started: now}, &two, now))
	for _, line := range []string{
		"Daemon:        Error", "Reason:        line one Server: evil", "Failing since: 12:00", "Last sync:     never",
		"Server events: connected", "Password:      not in memory", "Server:        https://one", "Other devices: 2",
	} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("there is no line %q in:\n%s", line, text)
		}
	}
	if got := tray.FactsText((tray.View{Database: "/vault"}).Facts(nil, nil, now)); !strings.Contains(got, "Not running") {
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

func TestCopies(t *testing.T) {
	main := tray.View{Running: true, Report: status.Report{State: status.Synced}}
	usb := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Away}}
	newCopy := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Error, Cause: status.CauseSetup}}
	for _, view := range []tray.View{main, usb, newCopy} {
		if find(view.Menu(now).Items, tray.RemoveCopy).Hidden {
			t.Errorf("%+v has no removal", view)
		}
	}
}

func TestHiddenMainCopy(t *testing.T) {
	usb := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Away}}.Menu(now)
	menus := []tray.Menu{usb, usb}
	noServer := tray.View{Running: true, Report: status.Report{State: status.Error, Cause: status.CauseSetup}}.Menu(now)
	if !find(noServer.Items, tray.RemoveCopy).Hidden {
		t.Error("the main settings without a server have a removal")
	}
	if got := tray.Shown([]tray.Menu{noServer, menus[1]}); !slices.Equal(got, []int{1}) {
		t.Errorf("Shown() = %v", got)
	}
	if got := tray.Shown([]tray.Menu{noServer}); !slices.Equal(got, []int{0}) {
		t.Errorf("Shown() of one copy = %v", got)
	}
	if hidden := tray.Combine([]string{"a", "b", "c"}, []tray.Menu{noServer, menus[1], menus[1]}, 1); !hidden.Items[0].Hidden ||
		hidden.Items[1].Hidden {
		t.Errorf("the main settings without a server have a line: %+v", hidden.Items[:2])
	}
}

func TestCombine(t *testing.T) {
	main := tray.View{Running: true, Report: status.Report{State: status.Synced}}
	usb := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Away}}
	menus := []tray.Menu{main.Menu(now), usb.Menu(now)}
	single := tray.Combine([]string{"home"}, menus[:1], 0)
	combined := tray.Combine([]string{"home", "usb"}, menus, 1)
	if len(single.Items) != len(combined.Items) || len(single.Items) != len(menus[0].Items)+replica.MaxCopies {
		t.Fatalf("%d and %d items", len(single.Items), len(combined.Items))
	}
	if !single.Items[0].Hidden || single.Items[0].Title == "" {
		t.Errorf("one copy shows its line: %+v", single.Items[0])
	}
	first, second := combined.Items[0], combined.Items[1]
	lines := []string{first.Title, second.Title, fmt.Sprint(first.Checked, second.Checked, combined.Items[2].Hidden), combined.Tooltip}
	if !slices.Equal(lines, []string{"home: Synced", "usb: File not there", "false true true", "KeeRelay: File not there"}) {
		t.Errorf("combined %q", lines)
	}
}

// TestWorstIcon shows the copy that needs the user most.
func TestWorstIcon(t *testing.T) {
	synced := tray.View{Running: true, Report: status.Report{State: status.Synced}}.Menu(now)
	away := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Away}}.Menu(now)
	broken := tray.View{Running: true, Copy: true, Report: status.Report{State: status.Error}}.Menu(now)
	worst := tray.Combine([]string{"a", "b", "c"}, []tray.Menu{away, broken, synced}, 2)
	if worst.Icon != tray.IconError || worst.State != "Synced" {
		t.Errorf("worst %s, state %s", worst.Icon, worst.State)
	}
}

func TestCopyIndex(t *testing.T) {
	for action, want := range map[tray.Action]int{tray.CopyAction(0): 0, tray.CopyAction(7): 7, tray.CopyAction(8): -1,
		tray.CopyAction(-1): -1, "copy-x": -1, tray.Sync: -1} {
		index, ok := tray.CopyIndex(action)
		if ok != (want >= 0) || ok && index != want {
			t.Errorf("CopyIndex(%s) = %d, %v", action, index, ok)
		}
	}
}

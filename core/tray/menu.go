// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package tray has the menu, the icon and the texts of the system tray
// client. It turns a status report into things to show. It does no I/O.
package tray

import (
	"fmt"
	"strings"
	"time"

	"github.com/403-html/keerelay/core/status"
)

// Icon is the glyph in the tray.
type Icon string

// Icons of the tray.
const (
	IconSynced   Icon = "synced"
	IconSyncing  Icon = "syncing"
	IconWaiting  Icon = "waiting"
	IconOffline  Icon = "offline"
	IconPaused   Icon = "paused"
	IconStopped  Icon = "stopped"
	IconLocked   Icon = "locked"
	IconConflict Icon = "conflict"
	IconError    Icon = "error"
)

// Action is what a click on a menu item does.
type Action string

// Actions of the menu.
const (
	// Fix does what the status needs. It is hidden if nothing is necessary.
	Fix         Action = "fix"
	Sync        Action = "sync"
	Pause       Action = "pause"
	Open        Action = "open"
	History     Action = "history"
	Server      Action = "server"
	ConfigFile  Action = "config"
	Lock        Action = "lock"
	DaemonLogin Action = "daemon_login"
	TrayLogin   Action = "tray_login"
	Diagnostics Action = "diagnostics"
	Quit        Action = "quit"
)

// Item is one line of the menu. An item without a title is a separator.
type Item struct {
	Action   Action
	Title    string
	Hidden   bool
	Disabled bool
	// Checkbox items have a mark if Checked is true.
	Checkbox, Checked bool
	Items             []Item
}

// Menu is everything that the tray shows. The order and the number of the
// items are always the same.
type Menu struct {
	Icon    Icon
	Tooltip string
	// State is the name of the state, for example "Synced".
	State string
	// Database is the path of the linked database, or empty.
	Database string
	Items    []Item
}

// View is what the tray client knows.
type View struct {
	Running bool
	// Problem tells why there is no report, if the daemon runs.
	Problem string
	Report  status.Report
	// Database is the path of the linked database, or empty.
	Database string
	// DaemonLogin and TrayLogin tell what starts at login.
	DaemonLogin, TrayLogin bool
	// LoginHidden hides DaemonLogin on a system without support.
	LoginHidden bool
	// Copy is true for a copy other than the main copy.
	Copy bool
	// Version is the build of the tray client.
	Version string
	// Starting is true from a click on "Sync now" until the daemon reports.
	Starting bool
}

// look is how the tray shows a state.
type look struct {
	icon Icon
	name string
}

var looks = map[status.State]look{
	status.Synced:        {IconSynced, "Synced"},
	status.Synchronizing: {IconSyncing, syncing},
	status.Pending:       {IconSyncing, syncing},
	status.Waiting:       {IconWaiting, "Waiting"},
	status.Away:          {IconOffline, "File not there"},
	status.Offline:       {IconOffline, "Offline"},
	status.Paused:        {IconPaused, "Paused"},
	status.Locked:        {IconLocked, "Locked"},
	status.Conflict:      {IconConflict, "Conflict"},
	status.Error:         {IconError, "Error"},
}

// syncing is the name of a sync that runs or starts soon.
const syncing = "Syncing…"

var (
	stopped = look{IconStopped, "Not running"}
	// A new device is not a problem, so it is not red.
	notSetUp = look{IconOffline, "Not set up"}
	broken   = look{IconError, "Error"}
)

// Menu returns the menu. now is in the time zone of the user.
func (view View) Menu(now time.Time) Menu {
	look := view.look()
	title := look.name
	if detail := view.detail(now); detail != "" {
		title += " · " + detail
	}
	busy := look.icon == IconSyncing
	return Menu{
		// Some panels show markup in a tooltip, so it has no text of a server.
		Icon: look.icon, Tooltip: "KeeRelay: " + look.name, State: look.name, Database: view.Database,
		Items: []Item{
			{Action: Diagnostics, Title: title},
			{Action: Fix, Title: view.remedyTitle(), Hidden: view.Remedy() == None},
			{},
			// The first line already says that a sync runs.
			{Action: Sync, Title: "Sync now", Disabled: !view.linked() || busy},
			{Action: Open, Title: "Open database", Disabled: view.Database == ""},
			{Action: History, Title: "History…", Disabled: !view.linked()},
			{},
			{Title: "Settings", Items: view.settings()},
			{Action: Quit, Title: "Quit"},
		},
	}
}

// settings hides the items that need a server on a new device. A
// separator cannot be hidden, so the hidden items are next to Diagnostics.
func (view View) settings() []Item {
	setup := view.setup()
	return []Item{
		{
			Action: Pause, Title: "Automatic sync", Disabled: !view.linked(), Hidden: setup,
			Checkbox: true, Checked: view.Running && !view.Report.Paused,
		},
		// "Set up this device…" in the menu does the same.
		{Action: Server, Title: "Server connection…", Disabled: !view.Running, Hidden: setup},
		{Action: ConfigFile, Title: "Edit the settings file", Disabled: view.Database == "", Hidden: setup},
		{Action: Lock, Title: "Forget the password", Disabled: !view.linked(), Hidden: setup},
		{Action: AddCopy, Title: "Add a copy…", Disabled: !view.Running, Hidden: setup},
		{Action: RemoveCopy, Title: "Remove this copy…", Disabled: !view.Running, Hidden: setup && !view.Copy},
		{Action: Diagnostics, Title: "Diagnostics…"},
		{},
		{
			Action: DaemonLogin, Title: "Start the daemon at login", Checkbox: true,
			Checked: view.DaemonLogin, Hidden: view.LoginHidden,
		},
		{Action: TrayLogin, Title: "Show this icon at login", Checkbox: true, Checked: view.TrayLogin},
	}
}

func (view View) look() look {
	if view.Problem != "" {
		return broken
	}
	if !view.Running {
		return stopped
	}
	if view.setup() {
		return notSetUp
	}
	if view.Starting {
		return looks[status.Synchronizing]
	}
	if look, ok := looks[view.Report.State]; ok {
		return look
	}
	return broken
}

// setup reports if the device has no link to a server yet.
func (view View) setup() bool {
	return view.Remedy() == Connect && view.Report.Cause == status.CauseSetup
}

// linked reports if the daemon can do the commands that need a server.
func (view View) linked() bool { return view.Running && !view.setup() }

// Remedy is the one thing that the status needs from the user.
type Remedy string

// Remedies for a status. None means that nothing is necessary.
const (
	None    Remedy = ""
	Start   Remedy = "start"
	Review  Remedy = "review"
	Unlock  Remedy = "unlock"
	Connect Remedy = "connect"
	Accept  Remedy = "accept"
)

var causeRemedies = map[status.Cause]Remedy{
	status.CauseLocked: Unlock, status.CauseSetup: Connect, status.CauseAccess: Connect, status.CauseRestored: Accept,
}

// Remedy returns what Fix does.
func (view View) Remedy() Remedy {
	switch {
	case view.Problem != "":
		return None
	case !view.Running:
		return Start
	case view.Report.Conflicts > 0:
		return Review
	case view.Report.State == status.Locked:
		return Unlock
	case view.Report.State == status.Error, view.Report.State == status.Paused:
		return causeRemedies[view.Report.Cause]
	}
	return None
}

var remedyTitles = map[Remedy]string{
	// A hidden item also needs a title, or it is a separator.
	None:  "-",
	Start: "Start the daemon", Unlock: "Unlock…", Accept: "Accept the restored revision…",
}

func (view View) remedyTitle() string {
	remedy := view.Remedy()
	switch {
	case remedy == Review && view.Report.Conflicts == 1:
		return "Review 1 conflict…"
	case remedy == Review:
		return fmt.Sprintf("Review %d conflicts…", view.Report.Conflicts)
	case view.setup():
		return "Set up this device…"
	case remedy == Connect:
		return "Connect again…"
	}
	return remedyTitles[remedy]
}

// maxDetail is the longest reason in the menu, in characters. The
// diagnostics have the full text.
const maxDetail = 48

// detail adds to the name of the state on its line, or is empty. The
// item of the remedy explains the other states.
func (view View) detail(now time.Time) string {
	report := view.Report
	switch {
	case view.Problem != "":
		return shorten(view.Problem)
	case !view.Running, view.setup(), view.Starting:
		return ""
	}
	switch report.State {
	case status.Synced:
		return "checked " + clock(report.Checked, now)
	case status.Offline:
		return "since " + clock(report.Failing, now)
	case status.Paused, status.Error:
		// The last sync of the user possibly failed.
		return shorten(report.Message)
	case status.Waiting:
		return "another program uses the database"
	}
	return ""
}

// shorten makes one short line from a text of the server or the daemon.
func shorten(text string) string {
	chars := []rune(strings.Join(strings.Fields(text), " "))
	if len(chars) <= maxDetail {
		return string(chars)
	}
	return string(chars[:maxDetail-1]) + "…"
}

// clock returns the time, and also the date if it is not today.
func clock(when, now time.Time) string {
	if when.IsZero() {
		return "never"
	}
	when = when.In(now.Location())
	if when.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return when.Format("15:04")
	}
	return when.Format(minutes)
}

const minutes = "2006-01-02 15:04"

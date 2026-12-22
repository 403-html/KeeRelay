// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"errors"

	"github.com/403-html/keerelay/core/replica"
)

// ErrCancelled means that the user closed a dialog.
var ErrCancelled = errors.New("cancelled")

// Question has one or two answers and a way out.
type Question struct {
	Title, Text string
	// First and Second are the buttons. Second can be empty.
	First, Second string
	Cancel        string
	// Danger means that the first answer removes something.
	Danger bool
}

// Prompt asks for a text. Problem tells why the last answer failed.
type Prompt struct {
	Title, Text, Problem string
	// Button is the text of the button that sends the answer.
	Button string
}

// Connection is the form for the server. Both values can be empty.
type Connection struct{ Server, Code string }

// List lets the user select one line.
type List struct {
	Title, Text string
	Rows        []Line
	// Button is the text of the button for the selected line.
	Button string
}

// Line is one row of a list.
type Line struct{ Title, Detail string }

// Fact is one named value of the diagnostics.
type Fact struct{ Name, Value string }

// Buttons of a conflict.
const (
	KeepLocal  = "Keep this device"
	KeepRemote = "Keep the server"
	Later      = "Later"
)

// NoTrayText is for a desktop that does not show tray icons.
const NoTrayText = "KeeRelay runs, but this desktop does not show tray icons. You do not see its status, its menu or " +
	"its icon.\n\nOn GNOME, install the extension \"AppIndicator and KStatusNotifierItem Support\". " +
	"The sync works without the icon."

// RunningText is for a second start of the tray client.
const RunningText = "KeeRelay already runs. Click its icon in the system tray for the status and the menu."

// DatabaseQuestion asks for the database of a new device. filled is true
// if the server already has a database. problem is about the last file.
func DatabaseQuestion(filled bool, problem string) Question {
	question := Question{
		Title: "Database", Text: "The server has no database yet. Select the one to upload.",
		First: "Select the file…", Cancel: "Cancel",
	}
	if filled {
		question.Text = "The server already has your database. Select where to save it on this device."
		question.First, question.Second = "Download it…", "I have a copy…"
	}
	if problem != "" {
		question.Text = problem + "\n\n" + question.Text
	}
	return question
}

// FileProblem tells why a database does not fit, if another file can fix
// the error. selected is false if the damaged data can be a download.
func FileProblem(err error, selected bool) string {
	switch {
	case errors.Is(err, replica.ErrNoAncestor):
		return "The file that you selected is not a copy of the database on the server. KeeRelay did not change it. " +
			"To keep its entries, download the database to a new file. " +
			"Then merge your old file into it with your KeePass app."
	case selected && errors.Is(err, replica.ErrCorrupt):
		return "The file that you selected is not a complete KeePass database. KeeRelay did not change it."
	}
	return ""
}

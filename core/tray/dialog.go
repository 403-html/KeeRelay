// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import "errors"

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

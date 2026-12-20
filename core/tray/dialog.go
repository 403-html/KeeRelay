// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import "errors"

// ErrCancelled means that the user closed a dialog.
var ErrCancelled = errors.New("cancelled")

// Question has one or two answers and a way out.
type Question struct {
	Title, Text string
	// Private means that the text has database content. Other users of the
	// computer must not see it, for example in the list of processes.
	Private bool
	// First and Second are the buttons. Second can be empty.
	First, Second string
	Cancel        string
}

// Connection is the form for the server. Both values can be empty.
type Connection struct{ Server, Token string }

// List lets the user select one line.
type List struct {
	Title, Text string
	Rows        []string
	// Button is the text of the button for the selected line.
	Button string
}

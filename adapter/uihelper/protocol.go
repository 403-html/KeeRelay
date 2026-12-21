// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package uihelper shows the dialogs of the tray client in the windows of
// a helper program. The tray client sends one request for each dialog
// through a pipe, and the helper sends the answer back.
package uihelper

import "github.com/403-html/keerelay/core/tray"

// Version changes with each change to the messages. The tray client uses
// only a helper with the same version.
const Version = 1

// Kind is the type of a dialog.
type Kind string

// Kinds of dialogs. Each one is a method of the tray.Dialogs port.
const (
	Ask     Kind = "ask"
	Connect Kind = "connect"
	Secret  Kind = "secret"
	File    Kind = "file"
	Pick    Kind = "pick"
	Choose  Kind = "choose"
	Show    Kind = "show"
	Facts   Kind = "facts"
	Fail    Kind = "fail"
)

// Request is one dialog. Only the fields of its kind have values.
type Request struct {
	Kind     Kind           `json:"kind"`
	Question *tray.Question `json:"question,omitempty"`
	Prompt   *tray.Prompt   `json:"prompt,omitempty"`
	List     *tray.List     `json:"list,omitempty"`
	Conflict *tray.Conflict `json:"conflict,omitempty"`
	Facts    []tray.Fact    `json:"facts,omitempty"`
	// Title and Text are for Show, Fail and File.
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	// Create asks for the path of a new file.
	Create bool `json:"create,omitempty"`
}

// Answer is the reply to one request. The first message of the helper is
// an answer with Ready and Version, before any request.
type Answer struct {
	Ready   bool `json:"ready,omitempty"`
	Version int  `json:"version,omitempty"`
	// Cancelled means that the user cancelled the dialog. Closed also
	// means that the user closed the window and that the helper ends.
	Cancelled bool `json:"cancelled,omitempty"`
	Closed    bool `json:"closed,omitempty"`
	// First is the first answer of Ask and Choose.
	First bool `json:"first,omitempty"`
	// Text is the secret or the path of a file.
	Text       string          `json:"text,omitempty"`
	Connection tray.Connection `json:"connection"`
	Index      int             `json:"index,omitempty"`
}

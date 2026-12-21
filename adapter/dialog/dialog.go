// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package dialog asks the user with the native dialogs of the system. On
// Linux, it needs the program zenity.
package dialog

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/ncruces/zenity"

	"github.com/403-html/keerelay/core/tray"
)

// Size of a dialog with a long text or a list, in pixels.
const (
	width  = 640
	height = 420
	// lowHeight is for a short text.
	lowHeight = 180
)

// ErrProgram means that the system cannot show a dialog.
var ErrProgram = errors.New("install the program zenity to see the dialogs of KeeRelay")

// ErrRow means that a list has a row that is not safe to show.
var ErrRow = errors.New("a row of the list starts with a minus sign")

// Dialogs implements the tray.Dialogs port.
type Dialogs struct{}

// Begin does nothing. Each dialog has its own window.
func (Dialogs) Begin(ctx context.Context) (context.Context, func()) { return ctx, func() {} }

// Ask shows a question. It returns true for the first answer.
func (Dialogs) Ask(ctx context.Context, question tray.Question) (bool, error) {
	return message(ctx, question)
}

// Choose shows a conflict. Its text has database content.
func (Dialogs) Choose(ctx context.Context, conflict tray.Conflict) (bool, error) {
	return private(ctx, tray.Question{
		Title: conflict.Title, Text: conflict.Text(),
		First: tray.KeepLocal, Second: tray.KeepRemote, Cancel: tray.Later,
	}, height)
}

// Facts shows the facts as a text that the user can copy.
func (dialogs Dialogs) Facts(ctx context.Context, title string, facts []tray.Fact) error {
	return dialogs.Show(ctx, title, tray.FactsText(facts))
}

func message(ctx context.Context, question tray.Question) (bool, error) {
	options := []zenity.Option{
		zenity.Context(ctx), zenity.Title(question.Title),
		zenity.OKLabel(question.First), zenity.CancelLabel(question.Cancel),
	}
	if question.Second != "" {
		options = append(options, zenity.ExtraButton(question.Second))
	}
	err := zenity.Question(question.Text, options...)
	if question.Second != "" && errors.Is(err, zenity.ErrExtraButton) {
		return false, nil
	}
	return err == nil, result(err)
}

// Secret asks for a secret. The dialog does not show the characters.
func (Dialogs) Secret(ctx context.Context, prompt tray.Prompt) (string, error) {
	answer, err := zenity.Entry(promptText(prompt), zenity.Context(ctx), zenity.Title(prompt.Title),
		zenity.HideText(), zenity.OKLabel(prompt.Button))
	return answer, result(err)
}

// promptText puts the problem first, so that the user sees it.
func promptText(prompt tray.Prompt) string {
	if prompt.Problem == "" {
		return prompt.Text
	}
	return prompt.Problem + "\n\n" + prompt.Text
}

// File asks for a database, or with create for the path of a new one.
func (Dialogs) File(ctx context.Context, title string, create bool) (string, error) {
	options := []zenity.Option{
		zenity.Context(ctx), zenity.Title(title),
		zenity.FileFilter{Name: "KeePass database", Patterns: []string{"*.kdbx"}, CaseFold: true},
	}
	selectFile := zenity.SelectFile
	if create {
		selectFile = zenity.SelectFileSave
		options = append(options, zenity.Filename("vault.kdbx"))
	}
	path, err := selectFile(options...)
	return path, result(err)
}

// Pick shows a list and returns the index of the selected row.
func (Dialogs) Pick(ctx context.Context, list tray.List) (int, error) {
	var rows []string
	for _, line := range list.Rows {
		rows = append(rows, line.Title+"   "+line.Detail)
	}
	// The program reads such a row as an option.
	if slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, "-") }) {
		return 0, ErrRow
	}
	row, err := zenity.List(list.Text, rows, zenity.Context(ctx), zenity.Title(list.Title),
		zenity.OKLabel(list.Button), zenity.CancelLabel("Close"), zenity.Width(width), zenity.Height(height))
	if err := result(err); err != nil {
		return 0, err
	}
	index := slices.Index(rows, row)
	if index < 0 {
		// The user pressed the button without a selected row.
		return 0, tray.ErrCancelled
	}
	return index, nil
}

// Show shows a text that the user can copy.
func (Dialogs) Show(ctx context.Context, title, text string) error {
	_, err := private(ctx, tray.Question{Title: title, Text: text, First: "Close"}, height)
	if errors.Is(err, tray.ErrCancelled) {
		return nil
	}
	return err
}

// Fail shows an error. Its text can have paths and texts of the server.
func (Dialogs) Fail(ctx context.Context, text string) error {
	_, err := private(ctx, tray.Question{Title: "KeeRelay error", Text: text, First: "Close"}, lowHeight)
	if errors.Is(err, tray.ErrCancelled) {
		return nil
	}
	return err
}

// result maps the errors of the dialogs.
func result(err error) error {
	switch {
	case errors.Is(err, zenity.ErrCanceled):
		return tray.ErrCancelled
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrProgram, err)
	}
	return err
}

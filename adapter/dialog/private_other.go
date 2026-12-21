// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux

package dialog

import (
	"context"
	"errors"

	"github.com/ncruces/zenity"

	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/tray"
)

// private shows a normal dialog. These systems do not put the text into
// the arguments of a process.
func private(ctx context.Context, question tray.Question, _ int) (bool, error) {
	if question.Cancel != "" {
		return message(ctx, question)
	}
	err := zenity.Info(question.Text, zenity.Context(ctx), zenity.Title(question.Title), zenity.OKLabel(question.First))
	return !errors.Is(err, zenity.ErrCanceled), result(err)
}

// Connect asks for the address and then for the code. These systems have
// no dialog with two fields and own labels.
func (dialogs Dialogs) Connect(ctx context.Context, prompt tray.Prompt) (tray.Connection, error) {
	server, err := zenity.Entry(promptText(prompt)+"\n\nSetup string or server address:", zenity.Context(ctx), zenity.Title(prompt.Title))
	if err := result(err); err != nil {
		return tray.Connection{}, err
	}
	if _, ok := setup.Parse(server); ok {
		// The setup string has the code.
		return tray.Connection{Server: server}, nil
	}
	code, err := dialogs.Secret(ctx, tray.Prompt{
		Title: prompt.Title, Text: "Code. It can be empty for a connected device.", Button: prompt.Button,
	})
	return tray.Connection{Server: server, Code: code}, err
}

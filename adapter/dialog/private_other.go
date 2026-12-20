// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux

package dialog

import (
	"context"
	"errors"

	"github.com/ncruces/zenity"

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

// Connect asks for the address and then for the token. These systems have
// no dialog with two fields and own labels.
func (dialogs Dialogs) Connect(ctx context.Context, title, text string) (tray.Connection, error) {
	server, err := zenity.Entry(text+"\n\nServer address:", zenity.Context(ctx), zenity.Title(title))
	if err := result(err); err != nil {
		return tray.Connection{}, err
	}
	token, err := dialogs.Secret(ctx, title, "Token. It can be empty for a connected device.")
	return tray.Connection{Server: server, Token: token}, err
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package uihelper

import (
	"context"
	"errors"

	"github.com/403-html/keerelay/core/tray"
)

// Ask implements the tray.Dialogs port.
func (dialogs *Dialogs) Ask(ctx context.Context, question tray.Question) (bool, error) {
	answer, err := dialogs.call(ctx, Request{Kind: Ask, Question: &question})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.Ask(ctx, question)
	}
	return answer.First, err
}

// Connect implements the tray.Dialogs port.
func (dialogs *Dialogs) Connect(ctx context.Context, prompt tray.Prompt) (tray.Connection, error) {
	answer, err := dialogs.call(ctx, Request{Kind: Connect, Prompt: &prompt})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.Connect(ctx, prompt)
	}
	return answer.Connection, err
}

// Secret implements the tray.Dialogs port.
func (dialogs *Dialogs) Secret(ctx context.Context, prompt tray.Prompt) (string, error) {
	answer, err := dialogs.call(ctx, Request{Kind: Secret, Prompt: &prompt})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.Secret(ctx, prompt)
	}
	return answer.Text, err
}

// File implements the tray.Dialogs port.
func (dialogs *Dialogs) File(ctx context.Context, title string, create bool) (string, error) {
	answer, err := dialogs.call(ctx, Request{Kind: File, Title: title, Create: create})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.File(ctx, title, create)
	}
	return answer.Text, err
}

// Pick implements the tray.Dialogs port.
func (dialogs *Dialogs) Pick(ctx context.Context, list tray.List) (int, error) {
	answer, err := dialogs.call(ctx, Request{Kind: Pick, List: &list})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.Pick(ctx, list)
	}
	if err == nil && (answer.Index < 0 || answer.Index >= len(list.Rows)) {
		return 0, errors.New("the helper selected a row that is not there")
	}
	return answer.Index, err
}

// Choose implements the tray.Dialogs port.
func (dialogs *Dialogs) Choose(ctx context.Context, conflict tray.Conflict) (bool, error) {
	answer, err := dialogs.call(ctx, Request{Kind: Choose, Conflict: &conflict})
	if errors.Is(err, errFallback) {
		return dialogs.fallback.Choose(ctx, conflict)
	}
	return answer.First, err
}

// Show implements the tray.Dialogs port.
func (dialogs *Dialogs) Show(ctx context.Context, title, text string) error {
	return dialogs.inform(ctx, Request{Kind: Show, Title: title, Text: text},
		func() error { return dialogs.fallback.Show(ctx, title, text) })
}

// Facts implements the tray.Dialogs port.
func (dialogs *Dialogs) Facts(ctx context.Context, title string, facts []tray.Fact) error {
	return dialogs.inform(ctx, Request{Kind: Facts, Title: title, Facts: facts},
		func() error { return dialogs.fallback.Facts(ctx, title, facts) })
}

// Fail implements the tray.Dialogs port.
func (dialogs *Dialogs) Fail(ctx context.Context, text string) error {
	return dialogs.inform(ctx, Request{Kind: Fail, Text: text},
		func() error { return dialogs.fallback.Fail(ctx, text) })
}

// inform shows a text. To close it is not an error.
func (dialogs *Dialogs) inform(ctx context.Context, request Request, fallback func() error) error {
	_, err := dialogs.call(ctx, request)
	switch {
	case errors.Is(err, errFallback):
		return fallback()
	case errors.Is(err, tray.ErrCancelled):
		return nil
	}
	return err
}

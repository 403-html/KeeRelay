// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package dialog

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/core/tray"
)

// program shows the dialogs. The tests replace it.
var program = "zenity"

// private shows a text that goes through a pipe. All users of the computer
// can read the arguments of a process, so the text must not be there.
func private(ctx context.Context, question tray.Question, height int) (bool, error) {
	command := exec.CommandContext(ctx, program, arguments(question, height)...)
	command.Stdin = strings.NewReader(question.Text)
	output, err := command.Output()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// zenity prints the label of an extra button.
		if question.Second != "" && strings.TrimSpace(string(output)) == question.Second {
			return false, nil
		}
		if exit.ExitCode() == 1 {
			return false, tray.ErrCancelled
		}
	}
	return err == nil, result(err)
}

func arguments(question tray.Question, height int) []string {
	list := []string{
		"--text-info", "--title", question.Title, "--ok-label", question.First,
		"--width", strconv.Itoa(width), "--height", strconv.Itoa(height), "--font", "monospace",
	}
	if question.Cancel != "" {
		list = append(list, "--cancel-label", question.Cancel)
	}
	if question.Second != "" {
		list = append(list, "--extra-button", question.Second)
	}
	return list
}

// Connect shows one form with the address and the token. The program
// prints one line for each field, so the token is in no argument.
func (Dialogs) Connect(ctx context.Context, title, text string) (tray.Connection, error) {
	output, err := exec.CommandContext(ctx, program, "--forms", "--title", title, "--text", text,
		"--add-entry", "Server address", "--add-password", "Token", "--ok-label", "Connect",
		"--separator", "\n").Output()
	if ctx.Err() != nil {
		return tray.Connection{}, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return tray.Connection{}, tray.ErrCancelled
	}
	server, token, _ := strings.Cut(strings.TrimSuffix(string(output), "\n"), "\n")
	return tray.Connection{Server: server, Token: token}, result(err)
}

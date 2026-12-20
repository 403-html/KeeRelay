// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package dialog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/tray"
)

// fake replaces zenity with a script. It returns the path of a file with
// the arguments and the input of the script.
func fake(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	seen := filepath.Join(dir, "seen")
	text := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + seen + "'\ncat > '" + seen + ".input'\n" + script
	path := filepath.Join(dir, "zenity")
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	old := program
	program = path
	t.Cleanup(func() { program = old })
	return seen
}

func TestPrivateText(t *testing.T) {
	question := tray.Question{
		Title: "Conflict", Text: "entry GitHub", Private: true,
		First: "Keep this device", Second: "Keep the server", Cancel: "Later",
	}
	for script, want := range map[string]struct {
		first bool
		err   error
	}{
		"exit 0":                          {true, nil},
		"echo 'Keep the server'; exit 1":  {false, nil},
		"exit 1":                          {false, tray.ErrCancelled},
		"echo 'something else'; exit 255": {false, errors.ErrUnsupported},
	} {
		seen := fake(t, script)
		first, err := Dialogs{}.Ask(context.Background(), question)
		if first != want.first || (err == nil) != (want.err == nil) ||
			errors.Is(want.err, tray.ErrCancelled) != errors.Is(err, tray.ErrCancelled) {
			t.Errorf("%s: %t, %v", script, first, err)
		}
		arguments, _ := os.ReadFile(seen)
		input, _ := os.ReadFile(seen + ".input")
		if strings.Contains(string(arguments), "GitHub") || string(input) != question.Text {
			t.Errorf("arguments %q, input %q", arguments, input)
		}
	}
}

func TestConnect(t *testing.T) {
	for script, want := range map[string]tray.Connection{
		"printf 'https://one\\na|b\\n'": {Server: "https://one", Token: "a|b"},
		"printf '\\nsecret\\n'":         {Token: "secret"},
		"printf '\\n\\n'":               {},
	} {
		fake(t, script)
		got, err := Dialogs{}.Connect(context.Background(), "title", "text")
		if got != want || err != nil {
			t.Errorf("%s: %+v, %v", script, got, err)
		}
	}
	fake(t, "exit 1")
	if _, err := (Dialogs{}).Connect(context.Background(), "title", "text"); !errors.Is(err, tray.ErrCancelled) {
		t.Errorf("error %v", err)
	}
}

func TestShow(t *testing.T) {
	fake(t, "exit 1")
	if err := (Dialogs{}).Show(context.Background(), "title", "text"); err != nil {
		t.Errorf("a closed dialog is the error %v", err)
	}
	program = filepath.Join(t.TempDir(), "missing")
	if err := (Dialogs{}).Show(context.Background(), "title", "text"); err == nil {
		t.Error("a missing program is not an error")
	}
	program = "keerelay-no-such-program"
	if err := (Dialogs{}).Show(context.Background(), "title", "text"); !errors.Is(err, ErrProgram) {
		t.Errorf("error %v", err)
	}
}

// TestFailIsPrivate checks that other users cannot read an error.
func TestFailIsPrivate(t *testing.T) {
	seen := fake(t, "exit 1")
	if err := (Dialogs{}).Fail(context.Background(), "/home/one/vault.kdbx"); err != nil {
		t.Errorf("a closed dialog is the error %v", err)
	}
	arguments, _ := os.ReadFile(seen)
	input, _ := os.ReadFile(seen + ".input")
	if strings.Contains(string(arguments), "vault") || string(input) != "/home/one/vault.kdbx" {
		t.Errorf("arguments %q, input %q", arguments, input)
	}
}

func TestPickRefusesOptions(t *testing.T) {
	_, err := Dialogs{}.Pick(context.Background(), tray.List{Rows: []string{"aa", "--text=evil"}})
	if !errors.Is(err, ErrRow) {
		t.Errorf("error %v", err)
	}
}

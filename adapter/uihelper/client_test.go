// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package uihelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/tray"
)

// fakeMode makes the test program a fake helper.
const fakeMode = "KEERELAY_FAKE_HELPER"

// Modes of the fake helper.
const (
	// modeEcho answers with the kind and the number of the request.
	modeEcho = "echo"
	modeOld  = "old"
	// modeClose closes the window at the first request.
	modeClose = "close"
	// modeCrash ends after the first message.
	modeCrash = "crash"
)

func TestMain(suite *testing.M) {
	if mode := os.Getenv(fakeMode); mode != "" {
		fake(mode)
		return
	}
	os.Exit(suite.Run())
}

func fake(mode string) {
	output, input := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	version := Version
	if mode == modeOld {
		version++
	}
	_ = output.Encode(Answer{Ready: true, Version: version})
	for number := 1; mode != modeCrash; number++ {
		var request Request
		if input.Decode(&request) != nil {
			return
		}
		answer := Answer{Text: fmt.Sprintf("%s %d", request.Kind, number), First: true, Index: 1}
		answer.Connection.Code = answer.Text
		if request.Kind == Show {
			answer.Cancelled = true
		}
		if mode == modeClose {
			answer = Answer{Cancelled: true, Closed: true}
		}
		_ = output.Encode(answer)
	}
}

// fallback records each dialog that it shows.
type fallback struct{ shown *[]string }

func (fallback fallback) add(kind Kind) { *fallback.shown = append(*fallback.shown, string(kind)) }

func (fallback fallback) Begin(ctx context.Context) (context.Context, func()) { return ctx, func() {} }

func (fallback fallback) Ask(context.Context, tray.Question) (bool, error) {
	fallback.add(Ask)
	return true, nil
}

func (fallback fallback) Connect(context.Context, tray.Prompt) (tray.Connection, error) {
	fallback.add(Connect)
	return tray.Connection{}, nil
}

func (fallback fallback) Secret(context.Context, tray.Prompt) (string, error) {
	fallback.add(Secret)
	return "fallback", nil
}

func (fallback fallback) File(context.Context, string, bool) (string, error) {
	fallback.add(File)
	return "", nil
}

func (fallback fallback) Pick(context.Context, tray.List) (int, error) {
	fallback.add(Pick)
	return 0, nil
}

func (fallback fallback) Choose(context.Context, tray.Conflict) (bool, error) {
	fallback.add(Choose)
	return false, nil
}

func (fallback fallback) Show(context.Context, string, string) error {
	fallback.add(Show)
	return nil
}

func (fallback fallback) Facts(context.Context, string, []tray.Fact) error {
	fallback.add(Facts)
	return nil
}

func (fallback fallback) Fail(context.Context, string) error {
	fallback.add(Fail)
	return nil
}

// helper returns dialogs with the fake helper in a mode.
func helper(t *testing.T, mode string) (*Dialogs, *[]string) {
	t.Helper()
	t.Setenv(fakeMode, mode)
	// Without this, the race detector waits one second at each exit.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shown := &[]string{}
	return New(program, fallback{shown}, func(task string, err error) {
		t.Errorf("%s: %v", task, err)
	}), shown
}

// TestOneWindowForATask checks that all dialogs of a task go to one
// helper, and that a dialog outside a task has its own helper.
func TestOneWindowForATask(t *testing.T) {
	dialogs, shown := helper(t, modeEcho)
	ctx, end := dialogs.Begin(t.Context())
	secret, err := dialogs.Secret(ctx, tray.Prompt{})
	if secret != "secret 1" || err != nil {
		t.Errorf("secret %q, %v", secret, err)
	}
	form, err := dialogs.Connect(ctx, tray.Prompt{})
	if form.Code != "connect 2" || err != nil {
		t.Errorf("connection %+v, %v", form, err)
	}
	end()
	if len(*shown) != 0 {
		t.Errorf("fallback %q", *shown)
	}
}

// TestEachKind sends each kind of dialog to its own helper.
func TestEachKind(t *testing.T) {
	dialogs, shown := helper(t, modeEcho)
	if path, err := dialogs.File(t.Context(), "", false); path != "file 1" || err != nil {
		t.Errorf("file %q, %v", path, err)
	}
	if index, err := dialogs.Pick(t.Context(), tray.List{Rows: make([]tray.Line, 2)}); index != 1 || err != nil {
		t.Errorf("index %d, %v", index, err)
	}
	if err := errors.Join(dialogs.Show(t.Context(), "", ""), dialogs.Facts(t.Context(), "", nil),
		dialogs.Fail(t.Context(), "")); err != nil {
		t.Error(err)
	}
	if len(*shown) != 0 {
		t.Errorf("fallback %q", *shown)
	}
}

// TestFirstAnswer gets the first answer of a question and of a conflict.
func TestFirstAnswer(t *testing.T) {
	dialogs, _ := helper(t, modeEcho)
	first, err := dialogs.Ask(t.Context(), tray.Question{})
	chose, chooseErr := dialogs.Choose(t.Context(), tray.Conflict{})
	if !first || !chose || err != nil || chooseErr != nil {
		t.Errorf("answers %t %t, %v %v", first, chose, err, chooseErr)
	}
}

// TestRowThatIsNotThere refuses an index outside the list.
func TestRowThatIsNotThere(t *testing.T) {
	dialogs, _ := helper(t, modeEcho)
	if _, err := dialogs.Pick(t.Context(), tray.List{Rows: make([]tray.Line, 1)}); err == nil {
		t.Error("the helper selected a row that is not there")
	}
}

// TestClosedWindow ends the task without the fallback.
func TestClosedWindow(t *testing.T) {
	dialogs, shown := helper(t, modeClose)
	ctx, end := dialogs.Begin(t.Context())
	defer end()
	for range 2 {
		if _, err := dialogs.Secret(ctx, tray.Prompt{}); !errors.Is(err, tray.ErrCancelled) {
			t.Errorf("error %v", err)
		}
	}
	if len(*shown) != 0 {
		t.Errorf("fallback %q", *shown)
	}
}

// TestFallback uses the fallback for a helper that does not work, also
// for all later dialogs.
func TestFallback(t *testing.T) {
	for _, mode := range []string{modeOld, modeCrash, "missing"} {
		dialogs, shown := helper(t, mode)
		if mode == "missing" {
			dialogs.program = filepath.Join(t.TempDir(), "keerelay-ui")
		}
		var logged []string
		dialogs.log = func(task string, err error) { logged = append(logged, task+": "+err.Error()) }
		ctx, end := dialogs.Begin(t.Context())
		answer, err := dialogs.Secret(ctx, tray.Prompt{})
		end()
		_ = dialogs.Fail(t.Context(), "")
		if answer != "fallback" || err != nil || len(*shown) != 2 {
			t.Errorf("%s: %q, %v, fallback %q", mode, answer, err, *shown)
		}
		// Only the start of the fallback has a message.
		if len(logged) != 1 || !strings.Contains(logged[0], dialogs.program) {
			t.Errorf("%s: log %q", mode, logged)
		}
	}
}

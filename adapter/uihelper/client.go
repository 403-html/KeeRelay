// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package uihelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/tray"
)

// Times of the helper.
const (
	// readyTime is the longest time to wait for the first message.
	readyTime = 10 * time.Second
	// closeTime is the time that the helper gets to close its window.
	closeTime = 5 * time.Second
)

// errFallback means that the helper cannot show the dialog.
var errFallback = errors.New("the helper cannot show the dialog")

// Port has the methods of the tray.Dialogs port, for the fallback.
type Port interface {
	Begin(ctx context.Context) (context.Context, func())
	Ask(ctx context.Context, question tray.Question) (bool, error)
	Connect(ctx context.Context, prompt tray.Prompt) (tray.Connection, error)
	Secret(ctx context.Context, prompt tray.Prompt) (string, error)
	File(ctx context.Context, title string, create bool) (string, error)
	Pick(ctx context.Context, list tray.List) (int, error)
	Choose(ctx context.Context, conflict tray.Conflict) (bool, error)
	Show(ctx context.Context, title, text string) error
	Facts(ctx context.Context, title string, facts []tray.Fact) error
	Fail(ctx context.Context, text string) error
}

// Dialogs implements the tray.Dialogs port with the helper. If the helper
// does not start, it uses the fallback for this dialog and all later ones.
type Dialogs struct {
	program  string
	fallback Port
	// log gets the reason when the fallback starts.
	log func(task string, err error)

	lock   sync.Mutex
	broken bool
}

// New returns the dialogs of the helper program at the path. log gets one
// message when the fallback starts.
func New(program string, fallback Port, log func(task string, err error)) *Dialogs {
	return &Dialogs{program: program, fallback: fallback, log: log}
}

type sessionKey struct{}

// Begin starts a window for the dialogs of one task. The helper starts
// with the first dialog, so a task without dialogs has no window.
func (dialogs *Dialogs) Begin(ctx context.Context) (context.Context, func()) {
	opened := &session{program: dialogs.program}
	return context.WithValue(ctx, sessionKey{}, opened), opened.close
}

// call sends one request. It returns errFallback if the helper does not
// work.
func (dialogs *Dialogs) call(ctx context.Context, request Request) (Answer, error) {
	dialogs.lock.Lock()
	broken := dialogs.broken
	dialogs.lock.Unlock()
	if broken {
		return Answer{}, errFallback
	}
	opened, ok := ctx.Value(sessionKey{}).(*session)
	if !ok {
		// A dialog outside a task has its own window.
		opened = &session{program: dialogs.program}
		defer opened.close()
	}
	answer, err := opened.send(ctx, request)
	if errors.Is(err, errFallback) {
		dialogs.useFallback(err)
	}
	return answer, err
}

// useFallback uses the fallback from now on. Only the first call logs.
func (dialogs *Dialogs) useFallback(err error) {
	dialogs.lock.Lock()
	first := !dialogs.broken
	dialogs.broken = true
	dialogs.lock.Unlock()
	if first {
		dialogs.log("dialog helper", fmt.Errorf("%s does not work, so the dialogs use the fallback: %w", dialogs.program, err))
	}
}

// session is one helper process with one window.
type session struct {
	program string

	lock    sync.Mutex
	process *exec.Cmd
	input   io.WriteCloser
	output  *json.Decoder
	// closed means that the user closed the window.
	closed bool
}

func (opened *session) send(ctx context.Context, request Request) (Answer, error) {
	opened.lock.Lock()
	defer opened.lock.Unlock()
	if opened.closed {
		return Answer{}, tray.ErrCancelled
	}
	if opened.process == nil {
		if err := opened.start(ctx); err != nil {
			opened.stop()
			return Answer{}, errors.Join(errFallback, err)
		}
	}
	if err := json.NewEncoder(opened.input).Encode(request); err != nil {
		return Answer{}, errors.Join(errFallback, err)
	}
	var answer Answer
	if err := opened.output.Decode(&answer); err != nil {
		if ctx.Err() != nil {
			return Answer{}, ctx.Err()
		}
		return Answer{}, errors.Join(errFallback, err)
	}
	opened.closed = answer.Closed
	if answer.Cancelled || answer.Closed {
		return answer, tray.ErrCancelled
	}
	return answer, nil
}

// start runs the helper and waits until it is ready.
func (opened *session) start(ctx context.Context) error {
	process := exec.CommandContext(ctx, opened.program)
	process.Stderr, process.WaitDelay = os.Stderr, closeTime
	input, err := process.StdinPipe()
	if err != nil {
		return err
	}
	output, err := process.StdoutPipe()
	if err != nil {
		return err
	}
	if err := process.Start(); err != nil {
		return err
	}
	opened.process, opened.input, opened.output = process, input, json.NewDecoder(output)
	// A helper that does not answer is stopped.
	timer := time.AfterFunc(readyTime, func() { _ = process.Process.Kill() })
	defer timer.Stop()
	var hello Answer
	if err := opened.output.Decode(&hello); err != nil {
		return err
	}
	if !hello.Ready || hello.Version != Version {
		return errors.New("the helper has another version")
	}
	return nil
}

// close ends the helper. The end of the input closes its window.
func (opened *session) close() {
	opened.lock.Lock()
	defer opened.lock.Unlock()
	opened.closed = true
	if opened.process == nil {
		return
	}
	_ = opened.input.Close()
	_ = opened.process.Wait()
	opened.process = nil
}

// stop ends a helper that did not start correctly.
func (opened *session) stop() {
	if opened.process == nil {
		return
	}
	_ = opened.process.Process.Kill()
	_ = opened.process.Wait()
	opened.process = nil
}

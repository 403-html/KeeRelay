// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"golang.org/x/term"

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/core/replica"
)

// prompt reads secrets from a terminal without an echo, or one line for
// each secret from a pipe.
type prompt struct {
	input  *os.File
	lines  *bufio.Reader
	output io.Writer
}

func newPrompt(input *os.File, output io.Writer) *prompt {
	return &prompt{input: input, lines: bufio.NewReader(input), output: output}
}

func (prompt *prompt) secret(ctx context.Context, text string) (string, error) {
	descriptor := int(prompt.input.Fd())
	if !term.IsTerminal(descriptor) {
		return wait(ctx, prompt.line)
	}
	old, err := term.GetState(descriptor)
	if err != nil {
		return "", err
	}
	_, _ = fmt.Fprint(prompt.output, text+": ")
	defer func() { _, _ = fmt.Fprintln(prompt.output) }()
	secret, err := wait(ctx, func() (string, error) {
		secret, err := term.ReadPassword(descriptor)
		return string(secret), err
	})
	if ctx.Err() != nil {
		// The read does not end, so turn on the echo again here.
		_ = term.Restore(descriptor, old)
	}
	return secret, err
}

// line reads one secret from a pipe.
func (prompt *prompt) line() (string, error) {
	line, err := prompt.lines.ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no secret on the standard input")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// wait returns the result of read, or an error if the context ends first.
func wait(ctx context.Context, read func() (string, error)) (string, error) {
	type answer struct {
		secret string
		err    error
	}
	answers := make(chan answer, 1)
	go func() {
		secret, err := read()
		answers <- answer{secret, err}
	}()
	select {
	case got := <-answers:
		return got.secret, got.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// asker asks the user for a secret.
type asker func(ctx context.Context, text string) (string, error)

// question is the error of a command that needs a secret from the user.
type question struct{ text string }

// Error implements error.
func (question question) Error() string { return "no answer: " + question.text }

// maxQuestions limits the secrets of one command, for example a few tries
// of the password for each database.
const maxQuestions = 20

var errTooManyQuestions = fmt.Errorf("the command asked more than %d questions", maxQuestions)

// askUnlocked runs a command that takes the lock of the directory. If it
// needs a secret, it ends, so nothing waits for the user with the lock.
// Then it starts again with the answer, because the state can be new.
func askUnlocked(ctx context.Context, user asker, run func(secret asker) error) error {
	answers := map[string][]string{}
	for range maxQuestions {
		// The command asks the same questions in the same order.
		used := map[string]int{}
		err := run(func(_ context.Context, text string) (string, error) {
			number := used[text]
			if number == len(answers[text]) {
				return "", question{text}
			}
			used[text]++
			return answers[text][number], nil
		})
		var open question
		if !errors.As(err, &open) {
			return err
		}
		secret, err := user(ctx, open.text)
		if err != nil {
			return err
		}
		answers[open.text] = append(answers[open.text], secret)
	}
	return errTooManyQuestions
}

// ask returns the credentials for a database. The environment variable
// counts for the first attempt only.
func (program *program) ask(ctx context.Context, keyFiles ...string) kdbxfile.Ask {
	return func(label string, attempt int) ([]*gkp.DBCredentials, error) {
		password := program.getenv(envPassword)
		if password != "" && attempt > 0 {
			return nil, fmt.Errorf("%w (%s)", replica.ErrCredentials, envPassword)
		}
		if password == "" {
			text := "Master password for the " + label
			if attempt > 0 {
				text = "The password is wrong, or key_file in config.yaml is wrong. " + text
			}
			var err error
			if password, err = program.secret(ctx, text); err != nil {
				return nil, err
			}
		}
		return credentials(password, keyFiles)
	}
}

// credentials returns the password with each key file and without one.
// Another device can add, change or remove the key file.
func credentials(password string, keyFiles []string) ([]*gkp.DBCredentials, error) {
	var list []*gkp.DBCredentials
	for _, keyFile := range keyFiles {
		if keyFile == "" {
			continue
		}
		creds, err := withKeyFile(password, keyFile)
		if err != nil {
			return nil, fmt.Errorf("key file: %w", err)
		}
		list = append(list, creds)
	}
	return append(list, gkp.NewPasswordCredentials(password)), nil
}

func withKeyFile(password, keyFile string) (*gkp.DBCredentials, error) {
	if password == "" {
		return gkp.NewKeyCredentials(keyFile)
	}
	return gkp.NewPasswordAndKeyCredentials(password, keyFile)
}

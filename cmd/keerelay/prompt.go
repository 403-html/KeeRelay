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
		line, err := prompt.lines.ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no secret on the standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	old, err := term.GetState(descriptor)
	if err != nil {
		return "", err
	}
	_, _ = fmt.Fprint(prompt.output, text+": ")
	defer func() { _, _ = fmt.Fprintln(prompt.output) }()
	type answer struct {
		secret []byte
		err    error
	}
	answers := make(chan answer, 1)
	go func() {
		secret, err := term.ReadPassword(descriptor)
		answers <- answer{secret, err}
	}()
	select {
	case got := <-answers:
		return string(got.secret), got.err
	case <-ctx.Done():
		// The read does not end, so turn on the echo again here.
		_ = term.Restore(descriptor, old)
		return "", ctx.Err()
	}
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
			if attempt > 0 {
				program.warnf("the password is wrong, or key_file in config.yaml is wrong")
			}
			var err error
			if password, err = program.secret(ctx, "Master password for the "+label); err != nil {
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

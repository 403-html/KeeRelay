// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package ipc

import (
	"errors"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/vault"
)

// codes are the errors that stay the same error on the other side of the
// socket. Other errors have only a text there.
var codes = []struct {
	code string
	err  error
}{
	{"locked", replica.ErrLocked},
	{"credentials", replica.ErrCredentials},
	{"token", replica.ErrNoToken},
	{"unauthorized", vault.ErrUnauthorized},
	{"not_a_code", vault.ErrNotACode},
	{"certificate", replica.ErrCertificate},
	{"unresolved", replica.ErrUnresolved},
	{"mismatch", setup.ErrMismatch},
	{"other_database", replica.ErrNoAncestor},
	{"corrupt", replica.ErrCorrupt},
}

func codeOf(err error) string {
	for _, item := range codes {
		if errors.Is(err, item.err) {
			return item.code
		}
	}
	return ""
}

func errorOf(code string) error {
	for _, item := range codes {
		if item.code == code {
			return item.err
		}
	}
	return nil
}

// remoteError is an error of the daemon with its text.
type remoteError struct {
	text  string
	cause error
}

// Error implements error.
func (remote remoteError) Error() string { return remote.text }

// Unwrap returns the error of the code, if there is one.
func (remote remoteError) Unwrap() error { return remote.cause }

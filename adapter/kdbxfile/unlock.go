// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
)

// maxAsks is the most questions for the password of one database.
const maxAsks = 3

// wrongKey is the start of the gokeepasslib errors for a wrong key. The
// library does not export these errors.
const wrongKey = "Wrong password?"

// Ask returns the credentials for a database. attempt starts at 0.
type Ask func(label string, attempt int) (*gkp.DBCredentials, error)

// Unlocker implements the client.Databases port. It asks for credentials
// only when it decrypts, and uses them again for the next database.
type Unlocker struct {
	Ask   Ask
	known []*gkp.DBCredentials
}

// Check finds damage without credentials.
func (unlocker *Unlocker) Check(data []byte) error {
	return Check(data)
}

// Open decrypts a database in memory.
func (unlocker *Unlocker) Open(label string, data []byte) (*gkp.Database, error) {
	for _, creds := range unlocker.known {
		db, err := unlock(data, creds)
		if !errors.Is(err, replica.ErrCredentials) {
			return db, err
		}
	}
	for attempt := range maxAsks {
		creds, err := unlocker.Ask(label, attempt)
		if err != nil {
			return nil, err
		}
		db, err := unlock(data, creds)
		if errors.Is(err, replica.ErrCredentials) {
			continue
		}
		if err == nil {
			unlocker.known = append(unlocker.known, creds)
		}
		return db, err
	}
	return nil, replica.ErrCredentials
}

// Encode encrypts a database in memory. It decrypts the result again, to
// make sure that the file opens before it replaces another file.
func (unlocker *Unlocker) Encode(db *gkp.Database) ([]byte, error) {
	var buffer bytes.Buffer
	if err := Encode(&buffer, db); err != nil {
		return nil, err
	}
	if _, err := unlock(buffer.Bytes(), db.Credentials); err != nil {
		return nil, fmt.Errorf("check of the merged database: %w", err)
	}
	return buffer.Bytes(), nil
}

// unlock tells a wrong key apart from a damaged file.
func unlock(data []byte, creds *gkp.DBCredentials) (*gkp.Database, error) {
	if err := Check(data); err != nil {
		return nil, err
	}
	db, err := Decode(bytes.NewReader(data), creds)
	if err == nil {
		return db, nil
	}
	if cause := errors.Unwrap(err); cause != nil && strings.HasPrefix(cause.Error(), wrongKey) {
		return nil, replica.ErrCredentials
	}
	return nil, fmt.Errorf("%w: %w", replica.ErrCorrupt, err)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package kdbxfile stores KeePass database files. It is the adapter for
// the app.Vaults port and uses gokeepasslib for the KDBX format.
package kdbxfile

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"os"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/atomicfile"
)

// Store opens and saves database files with one set of credentials.
// It implements the app.Vaults port.
type Store struct {
	Credentials *gkp.DBCredentials
}

// Open reads the database at path with the credentials of the store.
func (store Store) Open(path string) (*gkp.Database, error) {
	return Open(path, store.Credentials)
}

// Save writes db to path. It refuses to write to any path in inputs.
func (store Store) Save(db *gkp.Database, path string, inputs ...string) error {
	return Save(db, path, inputs...)
}

// CheckOutput returns an error if out is the same file as an input.
func (store Store) CheckOutput(out string, inputs ...string) error {
	return atomicfile.CheckOutput(out, inputs...)
}

// Open reads the database at path and unlocks its protected values.
// It opens the file read-only.
func Open(path string, creds *gkp.DBCredentials) (*gkp.Database, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return Decode(file, creds)
}

// Decode reads a database from r and unlocks its protected values. It
// checks the limits of the key derivation before it uses the key.
func Decode(reader io.Reader, creds *gkp.DBCredentials) (*gkp.Database, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if err := Check(data); err != nil {
		return nil, err
	}
	db := gkp.NewDatabase()
	db.Credentials = creds
	if err := gkp.NewDecoder(bytes.NewReader(data)).Decode(db); err != nil {
		return nil, fmt.Errorf("kdbx: decode: %w", err)
	}
	if err := checkHeaderHash(db); err != nil {
		return nil, err
	}
	if err := db.UnlockProtectedEntries(); err != nil {
		return nil, fmt.Errorf("kdbx: unlock: %w", err)
	}
	return db, nil
}

// Encode writes an unlocked database to w with fresh seeds and keys.
// The database stays unlocked after the call.
func Encode(writer io.Writer, db *gkp.Database) error {
	if err := Rekey(db); err != nil {
		return err
	}
	// Encode unlocks and locks again, so the values must be locked here.
	if err := db.LockProtectedEntries(); err != nil {
		return fmt.Errorf("kdbx: lock: %w", err)
	}
	encErr := gkp.NewEncoder(writer).Encode(db)
	if err := db.UnlockProtectedEntries(); err != nil && encErr == nil {
		encErr = fmt.Errorf("kdbx: unlock: %w", err)
	}
	return encErr
}

// Save writes db to path. It writes a temporary file first, syncs it and
// renames it. It refuses to write to any path in inputs.
func Save(db *gkp.Database, path string, inputs ...string) error {
	if err := atomicfile.CheckOutput(path, inputs...); err != nil {
		return err
	}
	return atomicfile.Write(path, func(writer io.Writer) error { return Encode(writer, db) })
}

// Rekey sets new random seeds, IVs and stream keys in the header.
// A new file must never use the keystream of an old file.
func Rekey(db *gkp.Database) error {
	headers := db.Header.FileHeaders
	if err := fill(headers.MasterSeed, headers.EncryptionIV); err != nil {
		return err
	}
	if db.Header.IsKdbx4() {
		if headers.KdfParameters != nil {
			if err := fill(headers.KdfParameters.Salt[:]); err != nil {
				return err
			}
		}
		return fill(db.Content.InnerHeader.InnerRandomStreamKey)
	}
	return fill(headers.TransformSeed, headers.ProtectedStreamKey, headers.StreamStartBytes)
}

func fill(bufs ...[]byte) error {
	for _, buf := range bufs {
		if _, err := rand.Read(buf); err != nil {
			return fmt.Errorf("kdbx: random: %w", err)
		}
	}
	return nil
}

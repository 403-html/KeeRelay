// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package client has the use cases of a device: the registration, the
// link to a local database, the sync and the conflict resolution.
package client

import (
	"context"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Remote is the port for the vault on the server. An error wraps
// vault.ErrStale, vault.ErrNotFound or replica.ErrUnavailable.
type Remote interface {
	Latest(ctx context.Context) (vault.Revision, error)
	Revisions(ctx context.Context) ([]vault.Revision, error)
	Download(ctx context.Context, number uint64) ([]byte, error)
	Upload(ctx context.Context, upload vault.Upload) (vault.Revision, error)
	Acknowledge(ctx context.Context, number uint64) error
	// Restore makes a new revision with the data of an old revision.
	Restore(ctx context.Context, number uint64, pre vault.Preconditions) (vault.Revision, error)
}

// Files is the port for the local database file.
type Files interface {
	Read(path string) ([]byte, error)
	// Create writes a new file. It returns replica.ErrExists if the
	// path is in use.
	Create(path string, data []byte) error
	// Replace makes a backup and replaces the file. It returns
	// replica.ErrLocalChanged if the digest of the old file is different.
	Replace(replacement replica.Replacement) error
	// Keep makes a backup of a received version that another program
	// replaced.
	Keep(data []byte) error
	// Idle returns replica.ErrBusy if a password manager has the file open.
	Idle(path string) error
}

// States is the port for the sync state and the encrypted snapshots.
type States interface {
	Load() (replica.State, error)
	// Save also removes the snapshots that the state does not need.
	Save(state replica.State) error
	Delete() error
	// Snapshot returns replica.ErrBaseLost if the data is not intact.
	Snapshot(sha string) ([]byte, error)
	SaveSnapshot(data []byte) error
}

// Databases is the port for the KDBX format.
type Databases interface {
	// Check finds damage without a password. It returns
	// replica.ErrCorrupt.
	Check(data []byte) error
	// CheckCost returns replica.ErrCost if a file needs much more work to
	// open than the local database.
	CheckCost(data, local []byte) error
	// Unlocked reports if Open has a password without a question.
	Unlocked() bool
	// Open decrypts a database. It asks for a password if necessary.
	Open(label string, data []byte) (*gkp.Database, error)
	Encode(db *gkp.Database) ([]byte, error)
}

// Pause waits for a time, or until the context ends.
type Pause func(ctx context.Context, delay time.Duration) error

// Service runs the use cases for one linked database.
type Service struct {
	// Database is the absolute path of the local database.
	Database string
	// Server is the address of the server.
	Server string
	// DeviceID is the ID of this device on the server.
	DeviceID string

	Remote    Remote
	Files     Files
	States    States
	Databases Databases
	Pause     Pause
	Now       func() time.Time
}

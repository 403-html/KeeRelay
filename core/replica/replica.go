// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package replica has the rules of a device that keeps a full copy of
// the vault: the sync decision, the local state and the conflicts.
package replica

import (
	"errors"

	"github.com/403-html/keerelay/core/vault"
)

// Errors of the sync rules and of the adapters of a device.
var (
	ErrNotConfigured = errors.New("this device is not set up, run init")
	ErrNotLinked     = errors.New("the database is not linked, run init")
	ErrNoToken       = errors.New("no device token in the credential store, run init")
	ErrServerChanged = errors.New("the config has a new server address, run init")
	ErrOtherVault    = errors.New("the server has another vault, run reset and then init")
	ErrOtherFile     = errors.New("the config has another database, run reset and then init")
	ErrMissing       = errors.New("the local database is missing, run init to download it")
	ErrExists        = errors.New("the file exists already")
	ErrCorrupt       = errors.New("the database is corrupt or incompatible")
	ErrNoAncestor    = errors.New("this file is not a copy of the database on the server. Download that database " +
		"to a new file, and then merge this file into it with your KeePass app")
	ErrRemoteReset = errors.New("the vault on the server is older than the last sync")
	ErrOldData     = errors.New("the server sent old data as a new revision")
	ErrNewKey      = errors.New("the remote database has another master key. " +
		"If you changed the key on another device, run sync -accept-key")
	ErrBaseLost     = errors.New("the common ancestor is not available")
	ErrLocalChanged = errors.New("another program changed the local database")
	ErrUnavailable  = errors.New("the server is not available")
	ErrCredentials  = errors.New("the password or the key file is wrong")
	ErrKeys         = errors.New("both sides changed the master key in different ways")
	ErrNoConflict   = errors.New("there is no such conflict")
	ErrOutdated     = errors.New("the databases changed after the conflict, run sync again")
	ErrBusy         = errors.New("another program uses the local database")
	ErrLocked       = errors.New("the merge needs the master password, run unlock")
	ErrSyncing      = errors.New("another keerelay command is running")
	ErrCertificate  = errors.New("the TLS certificate of the server is not valid")
	ErrNotRestored  = errors.New("the server has other data than the selected revision, look at the history")
	ErrOtherServer  = errors.New("the server address changed in the meantime, try again")
	ErrUnresolved   = errors.New("there are conflicts, select a version for each one first")
)

// Config has the settings that the user edits. It has no token.
type Config struct {
	Server   string `yaml:"server"`
	Database string `yaml:"database"`
	KeyFile  string `yaml:"key_file,omitempty"`
	// OldKeyFile opens the databases from before a change of the key file.
	OldKeyFile string `yaml:"old_key_file,omitempty"`
	CAFile     string `yaml:"ca_file,omitempty"`
	// Channel is latest or edge, for "keerelay update". Empty is latest.
	Channel string `yaml:"channel,omitempty"`
}

// Device is the registration of this device on a server. Its token is
// in the credential store and is valid for this server only.
type Device struct {
	Server   string `json:"server"`
	DeviceID string `json:"id"`
	Name     string `json:"name"`
}

// Synced is a revision with the digest of its data.
type Synced struct {
	Revision uint64 `json:"revision"`
	SHA256   string `json:"sha256"`
}

// SyncedOf returns the number and the digest of a server revision.
func SyncedOf(rev vault.Revision) Synced {
	return Synced{Revision: rev.Number, SHA256: rev.SHA256}
}

// Operation is what one sync step does.
type Operation string

// Sync operations. Adopt means that both sides have the same data, but
// the device did not record the revision yet. Restore is for the setup.
const (
	None     Operation = "none"
	Adopt    Operation = "adopt"
	Upload   Operation = "upload"
	Download Operation = "download"
	Merge    Operation = "merge"
	Restore  Operation = "restore"
)

// Decide selects the operation for a local digest and the latest
// revision. A zero latest revision means that the vault is empty.
func Decide(base Synced, localSHA string, latest vault.Revision) (Operation, error) {
	if err := checkHistory(base, latest); err != nil {
		return "", err
	}
	remote := SyncedOf(latest)
	switch {
	case latest.Number == 0:
		return Upload, nil
	case remote == base && localSHA == base.SHA256:
		return None, nil
	case remote.SHA256 == localSHA:
		return Adopt, nil
	case base.Revision == 0:
		return "", ErrNoAncestor
	case remote.SHA256 == base.SHA256:
		return Upload, nil
	case localSHA == base.SHA256:
		return Download, nil
	}
	return Merge, nil
}

// checkHistory refuses a server that lost or replaced the base revision,
// for example after a restore of an old server backup.
func checkHistory(base Synced, latest vault.Revision) error {
	if latest.Number < base.Revision {
		return ErrRemoteReset
	}
	if latest.Number == base.Revision && latest.SHA256 != base.SHA256 {
		return ErrRemoteReset
	}
	return nil
}

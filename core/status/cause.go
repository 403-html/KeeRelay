// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package status

import (
	"errors"
	"slices"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Cause is the kind of problem behind an error. Programs use it to offer
// the right action. The message is only for the user.
type Cause string

// Causes of an error. Other errors have no cause.
const (
	// CauseSetup means that the device is not set up.
	CauseSetup Cause = "setup"
	// CauseLocked means that a merge needs the master password.
	CauseLocked Cause = "locked"
	// CauseAccess means that the server does not accept the device.
	CauseAccess Cause = "access"
	// CauseRestored means that the server has old data as a new revision.
	CauseRestored Cause = "restored"
	// CauseSafety means that a check stopped the sync to protect the data.
	CauseSafety Cause = "safety"
)

var causeErrors = []struct {
	cause  Cause
	errors []error
}{
	{CauseSetup, []error{replica.ErrNotConfigured, replica.ErrNotLinked}},
	{CauseLocked, []error{replica.ErrLocked, replica.ErrCredentials}},
	{CauseAccess, []error{vault.ErrUnauthorized, replica.ErrNoToken, replica.ErrServerChanged}},
	{CauseRestored, []error{replica.ErrOldData}},
	{CauseSafety, []error{
		vault.ErrDigest, vault.ErrCorrupt, replica.ErrCorrupt, replica.ErrCertificate,
		replica.ErrOtherVault, replica.ErrOtherFile, replica.ErrNoAncestor, replica.ErrRemoteReset,
		replica.ErrNewKey, replica.ErrKeys, replica.ErrBaseLost, replica.ErrFlood, replica.ErrOldLocal,
		replica.ErrSmaller, replica.ErrCost, replica.ErrUnrelated,
	}},
}

// CauseOf returns the cause of an error, or an empty cause.
func CauseOf(err error) Cause {
	for _, item := range causeErrors {
		if slices.ContainsFunc(item.errors, func(target error) bool { return errors.Is(err, target) }) {
			return item.cause
		}
	}
	return ""
}

// ErrNotRunning means that there is no daemon.
var ErrNotRunning = errors.New("the daemon is not running, run \"keerelay daemon\"")

// Health describes the daemon and its settings. It has no secret.
type Health struct {
	Started time.Time `json:"started"`
	Process int       `json:"process"`
	// Live means that the event stream of the server is open.
	Live bool `json:"live"`
	// Unlocked means that the daemon has the master password.
	Unlocked   bool   `json:"unlocked"`
	ConfigFile string `json:"config_file"`
	Server     string `json:"server"`
	Database   string `json:"database"`
	DeviceName string `json:"device_name"`
	DeviceID   string `json:"device_id"`
	// Version is the build of the daemon. An older daemon has none.
	Version string `json:"version,omitempty"`
}

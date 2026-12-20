// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import "time"

// Device is a registered client device. The server keeps only the
// SHA-256 digest of the device token, never the token.
type Device struct {
	DeviceID  string     `json:"id"`
	Name      string     `json:"name"`
	TokenHash string     `json:"token_sha256"`
	Created   time.Time  `json:"created"`
	Revoked   *time.Time `json:"revoked,omitempty"`
	// Base is the last revision that the device synced. The device
	// needs it as the merge base of its next three-way merge.
	Base uint64 `json:"base"`
}

// Active reports if the device is not revoked.
func (device Device) Active() bool {
	return device.Revoked == nil
}

// MergeBases returns the bases of the active devices. Retention must
// keep these revisions, so that each device can merge.
func MergeBases(devices []Device) map[uint64]bool {
	bases := map[uint64]bool{}
	for _, device := range devices {
		if device.Active() && device.Base > 0 {
			bases[device.Base] = true
		}
	}
	return bases
}

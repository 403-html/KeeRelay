// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !windows

package autostart

// UserRegistry has no function, because only Windows has a registry.
type UserRegistry struct{}

// Has implements Registry.
func (UserRegistry) Has(string) bool { return false }

// Set implements Registry.
func (UserRegistry) Set(string, string) error { return ErrPlatform }

// Delete implements Registry.
func (UserRegistry) Delete(string) error { return ErrPlatform }

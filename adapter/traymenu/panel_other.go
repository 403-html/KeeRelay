// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !linux && !windows && !darwin

package traymenu

import (
	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// systemPanel guesses a dark panel, as on most desktops.
func systemPanel(tray.Icon) trayicon.Panel { return trayicon.Dark }

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package traymenu

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/403-html/keerelay/adapter/trayicon"
	"github.com/403-html/keerelay/core/tray"
)

// TestPanel guesses the panel of GNOME and KDE, and the variable wins.
func TestPanel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	for _, test := range []struct {
		desktop, scheme, variable string
		want                      trayicon.Panel
	}{
		{desktop: "ubuntu:GNOME", want: trayicon.Dark},
		{desktop: "KDE", want: trayicon.Light},
		{desktop: "KDE", scheme: "BreezeDark", want: trayicon.Dark},
		{desktop: "KDE", scheme: "BreezeClassic", want: trayicon.Light},
		{desktop: "ubuntu:GNOME", variable: "Light", want: trayicon.Light},
		{desktop: "KDE", variable: "dark", want: trayicon.Dark},
	} {
		t.Setenv("XDG_CURRENT_DESKTOP", test.desktop)
		t.Setenv(PanelVariable, test.variable)
		text := "[General]\nColorScheme=" + test.scheme + "\n"
		if err := os.WriteFile(filepath.Join(dir, "kdeglobals"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := panelFor(tray.IconSynced); got != test.want {
			t.Errorf("%+v: panel %d", test, got)
		}
	}
}

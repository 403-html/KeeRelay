// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppMenu(t *testing.T) {
	data := t.TempDir()
	menu := AppMenu{Program: "/home/a b/100%/keerelay", Data: data}
	// The second call replaces the files.
	for range 2 {
		if err := menu.Write(); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := os.ReadFile(filepath.Join(data, "applications", "keerelay.desktop"))
	if err != nil || !strings.Contains(string(entry), "\nExec=\"/home/a b/100%%/keerelay\" tray -daemon\nIcon=keerelay\n") {
		t.Errorf("entry %s: %v", entry, err)
	}
	icon, err := os.ReadFile(filepath.Join(data, "icons", "hicolor", "scalable", "apps", "keerelay.svg"))
	if err != nil || !strings.HasPrefix(string(icon), "<svg") {
		t.Errorf("icon: %v", err)
	}
}

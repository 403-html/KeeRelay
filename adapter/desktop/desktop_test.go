// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build !windows

package desktop

import (
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestLaunch(t *testing.T) {
	for script, good := range map[string]bool{"exit 0": true, "exit 3": false, "sleep 5": true} {
		start := time.Now()
		err := launch(exec.Command("sh", "-c", script), time.Second)
		if (err == nil) != good || time.Since(start) > 4*time.Second {
			t.Errorf("%s: %v after %s", script, err, time.Since(start))
		}
	}
	if err := launch(exec.Command("keerelay-no-such-program"), time.Second); err == nil {
		t.Error("a missing program is not an error")
	}
	if err := (Desktop{}).Open(""); err == nil {
		t.Error("an empty path is not an error")
	}
}

// TestOpener checks that the path is always one argument.
func TestOpener(t *testing.T) {
	const path = "/a b&c.kdbx"
	for _, system := range []string{"linux", "darwin", "windows"} {
		if _, args := opener(system, path); !slices.Contains(args, path) {
			t.Errorf("%s: arguments %q", system, args)
		}
	}
}

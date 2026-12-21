// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package autostart

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDaemonLogin(t *testing.T) {
	service, manager := newService(t, "linux")
	if login, err := service.AtLogin(); login || err != nil {
		t.Errorf("login %t, %v without a service", login, err)
	}
	if err := service.SetLogin(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	// systemctl makes the link.
	unit, _ := service.path()
	link := filepath.Join(filepath.Dir(unit), "default.target.wants", "keerelay.service")
	if err := os.MkdirAll(filepath.Dir(link), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(unit, link); err != nil {
		t.Fatal(err)
	}
	if login, _ := service.AtLogin(); !login {
		t.Error("the daemon does not start at login")
	}
	if err := service.SetLogin(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	// No command starts or stops the daemon.
	want := []string{
		"systemctl --user daemon-reload", "systemctl --user enable keerelay.service",
		"systemctl --user disable keerelay.service",
	}
	if !slices.Equal(manager.calls, want) {
		t.Errorf("calls %q", manager.calls)
	}
	windows, _ := newService(t, "windows")
	if _, err := windows.AtLogin(); !errors.Is(err, ErrPlatform) {
		t.Errorf("error %v", err)
	}
}

func TestLaunchdLogin(t *testing.T) {
	service, manager := newService(t, "darwin")
	for _, login := range []bool{true, false} {
		if err := service.SetLogin(context.Background(), login); err != nil {
			t.Fatal(err)
		}
		if got, err := service.AtLogin(); got != login || err != nil {
			t.Errorf("login %t, %v, want %t", got, err, login)
		}
	}
	if len(manager.calls) != 0 {
		t.Errorf("calls %q", manager.calls)
	}
}

// programs is a fake registry.
type programs map[string]string

func (programs programs) Has(name string) bool { return programs[name] != "" }

func (programs programs) Set(name, command string) error {
	programs[name] = command
	return nil
}

func (programs programs) Delete(name string) error {
	delete(programs, name)
	return nil
}

func newDesktop(t *testing.T, system string) Desktop {
	t.Helper()
	service, _ := newService(t, system)
	return Desktop{Service: service, Args: []string{"tray"}, Registry: programs{}}
}

func TestTrayLogin(t *testing.T) {
	for _, system := range []string{"linux", "darwin", "windows"} {
		desktop := newDesktop(t, system)
		// The second removal has nothing to remove.
		for _, login := range []bool{false, true, false, false} {
			if system == "windows" && !login && !desktop.Enabled() {
				continue
			}
			if err := desktop.Set(login); err != nil || desktop.Enabled() != login {
				t.Errorf("%s: enabled is not %t, %v", system, login, err)
			}
		}
	}
}

func TestTrayLoginContent(t *testing.T) {
	for system, want := range map[string]string{
		"linux":  `Exec=env "KEERELAY_CONFIG_DIR=/home/a <b> & \\$c" "/opt/my \\"\\$apps\\"/100%%/keerelay" "tray"`,
		"darwin": "<string>/home/a &lt;b&gt; &amp; $c</string>",
		// The launch agent starts the tray, not only the program.
		"darwin ": "/keerelay</string><string>tray</string></array>",
	} {
		if got := newDesktop(t, strings.TrimSpace(system)).content(); !strings.Contains(got, want) {
			t.Errorf("%s: the file does not have %s:\n%s", system, want, got)
		}
	}
	desktop := newDesktop(t, "windows")
	if err := desktop.Set(true); err != nil || !strings.HasSuffix(desktop.Registry.(programs)["keerelay"], `" tray -daemon`) {
		t.Errorf("programs %v, %v", desktop.Registry, err)
	}
}

func TestNameOfTheDirectory(t *testing.T) {
	plain, err := New("/config", false, "/bin/keerelay")
	if err != nil || plain.Name != "keerelay" || plain.EnvValue != "/config" {
		t.Errorf("service %+v, %v", plain, err)
	}
	one, _ := New("/one", true, "/bin/keerelay")
	two, _ := New("/two", true, "/bin/keerelay")
	if one.Name == two.Name || !strings.HasPrefix(one.Name, "keerelay-") {
		t.Errorf("names %q and %q", one.Name, two.Name)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package autostart

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

type manager struct {
	calls []string
	fail  string
}

func (manager *manager) run(_ context.Context, name string, args ...string) error {
	call := name + " " + strings.Join(args, " ")
	manager.calls = append(manager.calls, call)
	if manager.fail != "" && strings.Contains(call, manager.fail) {
		return errors.New(manager.fail)
	}
	return nil
}

func newService(t *testing.T, system string) (Service, *manager) {
	t.Helper()
	manager := &manager{}
	return Service{
		Name: "keerelay", Program: `/opt/my "$apps"/100%/keerelay`, Home: t.TempDir(),
		EnvName: "KEERELAY_CONFIG_DIR", EnvValue: `/home/a <b> & $c`, System: system, Run: manager.run,
	}, manager
}

func install(t *testing.T, service Service) (string, string) {
	t.Helper()
	path, err := service.Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(data)
}

func TestSystemd(t *testing.T) {
	service, manager := newService(t, "linux")
	path, unit := install(t, service)
	for _, line := range []string{
		`ExecStart="/opt/my \"$$apps\"/100%%/keerelay" daemon -no-time`,
		`Environment="KEERELAY_CONFIG_DIR=/home/a <b> & $c"`,
		"LimitCORE=0",
	} {
		if !slices.Contains(strings.Split(unit, "\n"), line) {
			t.Errorf("the unit does not have %s:\n%s", line, unit)
		}
	}
	if err := service.Uninstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unit is still there: %v", err)
	}
	want := []string{
		"systemctl --user daemon-reload", "systemctl --user enable keerelay.service",
		"systemctl --user restart keerelay.service", "systemctl --user disable --now keerelay.service",
		"systemctl --user daemon-reload",
	}
	if !slices.Equal(manager.calls, want) {
		t.Errorf("calls %q", manager.calls)
	}
	if err := service.Uninstall(context.Background()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error %v without a service", err)
	}
	manager.fail = "enable"
	if _, err := service.Install(context.Background()); err == nil {
		t.Error("a failure of systemctl must be an error")
	}
}

func TestLaunchd(t *testing.T) {
	service, manager := newService(t, "darwin")
	path, agent := install(t, service)
	decoder := xml.NewDecoder(strings.NewReader(agent))
	var texts []string
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("the property list is not valid: %v\n%s", err, agent)
		}
		if text, ok := token.(xml.CharData); ok {
			texts = append(texts, string(text))
		}
	}
	for _, text := range []string{service.Program, service.EnvValue, "sh.fireside.keerelay"} {
		if !slices.Contains(texts, text) {
			t.Errorf("the agent does not have %q", text)
		}
	}
	// The agent is not loaded, so bootout fails.
	manager.fail = "bootout"
	if err := service.Uninstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the agent is still there: %v", err)
	}
}

func TestOtherSystems(t *testing.T) {
	service, _ := newService(t, "windows")
	if _, err := service.Install(context.Background()); !errors.Is(err, ErrPlatform) {
		t.Errorf("error %v", err)
	}
	if err := service.Uninstall(context.Background()); !errors.Is(err, ErrPlatform) {
		t.Errorf("error %v", err)
	}
}

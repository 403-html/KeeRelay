// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/vault"
)

// controlled starts the control socket of a test server and returns the
// path of its config file.
func (server *testServer) controlled(dir string, owner controlled) string {
	server.t.Helper()
	control, err := listenControl(dir, owner, server.logger())
	if err != nil {
		server.t.Fatal(err)
	}
	server.t.Cleanup(func() { _ = control.Close() })
	return writeConfig(server.t, "data_dir: "+dir+"\ntls:\n  behind_proxy: true\n")
}

func (server *testServer) command(want int, args ...string) string {
	server.t.Helper()
	var out bytes.Buffer
	if status := control(args[0], args[1:], &out, func(string) string { return "" }); status != want {
		server.t.Fatalf("%v: exit %d", args, status)
	}
	return out.String()
}

func TestCodeCommand(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	path := writeConfig(t, "data_dir: "+dir+"\ntls:\n  behind_proxy: true\n")
	server.command(exitError, "code", "-config", path)
	server.controlled(dir, server.owner())
	if info, err := os.Stat(filepath.Join(dir, controlDir)); err != nil || info.Mode().Perm() != controlMode {
		t.Fatalf("control directory: %v, %v", info, err)
	}
	code := strings.Fields(server.command(exitOK, "code", "-config", path))[1]
	server.want(call{method: "POST", path: "/v1/devices", token: code, body: `{"name":"first"}`}, http.StatusCreated)
	server.command(exitError, "code", "-bad")
	server.command(exitError, "code", "-config", path+".missing")
	server.command(exitError, "code", "-config", path, "extra")
}

// TestDevicesCommand lists the devices and revokes one.
func TestDevicesCommand(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	path := server.controlled(dir, server.owner())
	phoneID, phone := server.register("phone")
	server.register("laptop")
	list := server.command(exitOK, "devices", "-config", path)
	if !strings.Contains(list, phoneID+`  "phone"`) || !strings.Contains(list, "REVOKED") || strings.Contains(list, phone) {
		t.Fatalf("devices:\n%s", list)
	}
	server.want(call{method: "GET", path: "/v1/vault", token: phone}, http.StatusNotFound)
	server.command(exitOK, "revoke", "-config", path, phoneID)
	server.want(call{method: "GET", path: "/v1/vault", token: phone}, http.StatusUnauthorized)
	if list := server.command(exitOK, "devices", "-config", path); strings.Count(list, " -\n") != 1 {
		t.Fatalf("devices after the revoke:\n%s", list)
	}
	server.command(exitError, "revoke", "-config", path, "missing")
	server.command(exitError, "revoke", "-config", path)
}

// broken is a server that fails each command.
type broken struct{}

func (broken) NewCode() (vault.Code, error) { return vault.Code{}, errBroken }

func (broken) Devices() []vault.Device { return nil }

func (broken) Revoke(string) error { return errBroken }

func TestControlErrors(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, t.TempDir())
	path := server.controlled(dir, broken{})
	before := server.logs.Len()
	for _, args := range [][]string{{"code", "-config", path}, {"revoke", "-config", path, "id"}} {
		if out := server.command(exitError, args...); out != "" {
			t.Errorf("%v printed %q", args, out)
		}
	}
	if strings.Count(server.logs.String()[before:], "control failed") != 2 {
		t.Errorf("logs = %s", server.logs.String()[before:])
	}
	if list := server.command(exitOK, "devices", "-config", path); !strings.HasPrefix(list, "ID") {
		t.Errorf("devices %q", list)
	}
	// The path of the config file is a file, so no directory can be below it.
	if _, err := listenControl(filepath.Join(path, "below-a-file"), broken{}, server.logger()); err == nil {
		t.Error("listenControl() below a file did not fail")
	}
}

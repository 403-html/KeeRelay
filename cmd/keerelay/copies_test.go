// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/core/status"
)

// copyClient returns the client of the daemon of a copy.
func (machine *machine) copyClient(name string) ipc.Client {
	return ipc.Client{Dir: filepath.Join(machine.env[envDir], "copies", name, ipc.DirName)}
}

// waitCopy polls the daemon of a copy until it has the state.
func (machine *machine) waitCopy(name string, state status.State, revision uint64) status.Report {
	machine.t.Helper()
	var report status.Report
	var err error
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		report, _, err = machine.copyClient(name).Wait(context.Background(), 0)
		if err == nil && report.State == state && report.Revision >= revision {
			return report
		}
	}
	machine.t.Fatalf("copy %s: report %+v, %v, want %s", name, report, err, state)
	return report
}

func TestCopyCommands(t *testing.T) {
	t.Parallel()
	home := newMachine(t, newHandler(t, &bytes.Buffer{}))
	home.create()
	home.run(exitOK, "init", "-server", serverURL, "-name", "home", home.path)
	usb := filepath.Join(home.dir, "usb", "vault.kdbx")
	check(t, os.MkdirAll(filepath.Dir(usb), 0o700))
	home.want(home.run(exitOK, "-copy", "usb", "init", "-server", serverURL, usb), "Downloaded", "-usb")
	home.want(home.run(exitOK, "-copy=usb", "status"), usb)
	home.want(home.run(exitOK, "status"), "Copies:   usb")
	home.want(home.run(exitError, "-copy", "two", "init", "-server", serverURL, home.path), "already the database")
	home.want(home.run(exitError, "-copy", "two", "status"), "there is no copy")
	home.want(home.run(exitError, "-copy", "USB", "status"), "lowercase")
	home.want(home.run(exitError, "-copy"), "needs a name")
	home.want(home.run(exitError, "-copy", "usb", "daemon", "install"), "main daemon")
	// The main copy also refuses the file of another copy.
	home.config("server: " + serverURL + "\ndatabase: " + usb + "\n")
	home.want(home.run(exitError, "sync"), "already the database")
	home.config("server: " + serverURL + "\ndatabase: " + home.path + "\n")
	home.want(home.run(exitOK, "-copy", "usb", "reset"), "revoked", `copy "usb" are removed`)
	if _, err := os.Stat(filepath.Join(home.env[envDir], "copies", "usb")); !os.IsNotExist(err) {
		t.Errorf("the copy stays: %v", err)
	}
	if _, err := os.Stat(usb); err != nil {
		t.Errorf("the reset removed the database of the copy: %v", err)
	}
}

func TestDaemonRunsCopies(t *testing.T) {
	t.Parallel()
	home := newMachine(t, newHandler(t, &bytes.Buffer{}))
	home.create()
	home.run(exitOK, "init", "-server", serverURL, "-name", "home", home.path)
	usb := filepath.Join(home.dir, "usb", "vault.kdbx")
	check(t, os.MkdirAll(filepath.Dir(usb), 0o700))
	home.run(exitOK, "-copy", "usb", "init", "-server", serverURL, usb)
	background, ctx := home.startDaemon(), context.Background()
	background.wait(status.Synced, background.revision(1))
	home.waitCopy("usb", status.Synced, 1)
	home.edit("second-pass")
	home.waitCopy("usb", status.Synced, 2)
	// An unplugged drive is not an error.
	check(t, os.Rename(usb, usb+".away"))
	home.waitCopy("usb", status.Away, 2)
	check(t, os.Rename(usb+".away", usb))
	home.waitCopy("usb", status.Synced, 2)
	names, err := background.client().Copies(ctx, "tablet")
	check(t, err)
	if !slices.Equal(names, []string{"tablet", "usb"}) {
		t.Fatalf("copies %v", names)
	}
	if report := home.waitCopy("tablet", status.Error, 0); report.Cause != status.CauseSetup {
		t.Errorf("report of a new copy %+v", report)
	}
	if _, err := home.copyClient("usb").Copies(ctx, ""); err == nil {
		t.Error("the daemon of a copy manages copies")
	}
	if _, err := ipc.Call(ctx, background.client().Dir, ipc.Request{Command: ipc.Copies, Remove: true}); err == nil {
		t.Error("a removal without a name is not an error")
	}
	home.want(home.run(exitOK, "-copy", "tablet", "reset"), `copy "tablet" are removed`)
	if names, err := background.client().Copies(ctx, ""); err != nil || !slices.Equal(names, []string{"usb"}) {
		t.Errorf("copies %v, %v", names, err)
	}
	background.stop()
	if !strings.Contains(background.log.String(), "copy=usb") {
		t.Errorf("log without the copy:\n%s", background.log)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	machine := newMachine(t, nil)
	machine.want(machine.run(exitOK, "version"), "keerelay ")
	machine.want(machine.run(exitOK, "--version"), "keerelay ")
	for want, settings := range map[string][]debug.BuildSetting{
		"unknown":                         nil,
		"abc":                             {{Key: "vcs.revision", Value: "abc"}},
		"0123456789ab-dirty (2026-12-22)": {{Key: "vcs.revision", Value: "0123456789abcdef"}, {Key: "vcs.modified", Value: "true"}, {Key: "vcs.time", Value: "2026-12-22T08:00:00Z"}},
	} {
		if got := versionOf(settings); got != want {
			t.Errorf("version %q, want %q", got, want)
		}
	}
}

// installer is a machine with an unpacked archive.
type installer struct {
	*machine
	home, bin, unpacked string
}

func newInstaller(t *testing.T) installer {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return installer{machine: newMachine(t, nil), home: home, bin: filepath.Join(home, ".local", "bin"), unpacked: t.TempDir()}
}

func (installer installer) unpack(name, content string) {
	installer.t.Helper()
	check(installer.t, os.WriteFile(filepath.Join(installer.unpacked, name), []byte(content), 0o600))
}

// install runs the program in a directory.
func (installer installer) install(dir string) string {
	installer.t.Helper()
	var output bytes.Buffer
	program := installer.program(&output)
	program.home.Dir = installer.env[envDir]
	check(installer.t, program.installFrom(installer.t.Context(), filepath.Join(dir, trayProgram), installer.home))
	return output.String()
}

func (installer installer) wantFile(path, content string) {
	installer.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), content) {
		installer.t.Errorf("%s has %q, want %q: %v", path, data, content, err)
	}
}

// TestInstall copies the programs, also over an old version, and also if
// the installed program does it.
func TestInstall(t *testing.T) {
	machine := newInstaller(t)
	installed := filepath.Join(machine.bin, trayProgram)
	machine.unpack(trayProgram, "one")
	machine.want(machine.install(machine.unpacked), "is not next to keerelay", "not in your PATH", "application menu")
	machine.unpack(trayProgram, "two")
	machine.unpack(helperProgram, "ui")
	machine.env["PATH"] = "/usr/bin:" + machine.bin
	if output := machine.install(machine.unpacked); strings.Contains(output, "PATH") || strings.Contains(output, "zenity") {
		t.Errorf("output %q", output)
	}
	machine.install(machine.bin)
	machine.wantFile(installed, "two")
	machine.wantFile(filepath.Join(machine.bin, helperProgram), "ui")
	if info, err := os.Stat(installed); err != nil || info.Mode().Perm() != programMode {
		t.Errorf("program %v: %v", info, err)
	}
	machine.wantFile(filepath.Join(machine.home, ".local", "share", "applications", "keerelay.desktop"), installed)
	machine.env["XDG_DATA_HOME"] = filepath.Join(machine.home, "data")
	machine.install(machine.unpacked)
	machine.wantFile(filepath.Join(machine.home, "data", "applications", "keerelay.desktop"), installed)
}

// TestInstallMovesTheLogin lets the icon at login start the new program.
func TestInstallMovesTheLogin(t *testing.T) {
	machine := newInstaller(t)
	machine.unpack(trayProgram, "one")
	old, err := desktopFor(machine.env[envDir], true, "/old/keerelay")
	check(t, err)
	check(t, old.SetTrayLogin(true))
	machine.install(machine.unpacked)
	files, err := filepath.Glob(filepath.Join(machine.home, ".config", "autostart", "*.desktop"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files %q: %v", files, err)
	}
	machine.wantFile(files[0], filepath.Join(machine.bin, trayProgram))
}

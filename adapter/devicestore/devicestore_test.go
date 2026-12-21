// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package devicestore

import (
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStateAndSnapshots(t *testing.T) {
	store := Store{Dir: filepath.Join(t.TempDir(), "keerelay")}
	if _, err := store.Load(); !errors.Is(err, replica.ErrNotLinked) {
		t.Fatalf("error %v without a state", err)
	}
	must(t, store.SaveSnapshot([]byte("one")))
	must(t, store.SaveSnapshot([]byte("two")))
	one, two := vault.Sum([]byte("one")), vault.Sum([]byte("two"))
	state := replica.State{Version: replica.StateVersion, Base: replica.Synced{Revision: 1, SHA256: one}}
	must(t, store.Save(state))
	if data, err := store.Snapshot(one); err != nil || string(data) != "one" {
		t.Fatalf("snapshot %q, %v", data, err)
	}
	if _, err := store.Snapshot(two); !errors.Is(err, replica.ErrBaseLost) {
		t.Fatalf("error %v for a snapshot without a use", err)
	}
	must(t, os.WriteFile(store.snapshotPath(one), []byte("damaged"), 0o600))
	if _, err := store.Snapshot(one); !errors.Is(err, replica.ErrBaseLost) {
		t.Fatalf("error %v for a damaged snapshot", err)
	}
	loaded, err := store.Load()
	must(t, err)
	if !reflect.DeepEqual(loaded, state) {
		t.Fatalf("state %+v, want %+v", loaded, state)
	}
	must(t, store.Delete())
	if files, _ := os.ReadDir(store.Dir); len(files) != 0 {
		t.Fatalf("files %v after the delete", files)
	}
}

func TestUnknownVersion(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	must(t, store.Save(replica.State{Version: replica.StateVersion + 1}))
	if _, err := store.Load(); err == nil {
		t.Fatal("Load() accepted an unknown version")
	}
}

// TestPermissions checks that other users cannot read the files.
func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses the permissions of the user profile")
	}
	store := Store{Dir: filepath.Join(t.TempDir(), "keerelay")}
	must(t, store.SaveConfig(replica.Config{Server: "https://keerelay.test"}))
	must(t, store.SaveSnapshot([]byte("one")))
	must(t, filepath.WalkDir(store.Dir, func(path string, entry fs.DirEntry, err error) error {
		must(t, err)
		info, err := entry.Info()
		must(t, err)
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s has mode %v", path, info.Mode())
		}
		return nil
	}))
}

func TestConfig(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if config, err := store.LoadConfig(); err != nil || config != (replica.Config{}) {
		t.Fatalf("config %+v, %v without a file", config, err)
	}
	want := replica.Config{Server: "https://keerelay.test", Database: "/vault.kdbx", KeyFile: "/key"}
	must(t, store.SaveConfig(want))
	if got, err := store.LoadConfig(); err != nil || got != want {
		t.Fatalf("config %+v, %v, want %+v", got, err, want)
	}
	for text, valid := range map[string]bool{"": true, "# comment\n": true, "sever: x\n": false, "server: [\n": false} {
		must(t, os.WriteFile(store.ConfigPath(), []byte(text), 0o600))
		if _, err := store.LoadConfig(); (err == nil) != valid {
			t.Errorf("config %q: error %v", text, err)
		}
	}
}

func TestCheckDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such mode")
	}
	store := Store{Dir: t.TempDir()}
	for mode, good := range map[os.FileMode]bool{0o700: true, 0o755: true, 0o770: false, 0o702: false} {
		must(t, os.Chmod(store.Dir, mode))
		if err := store.CheckDir(); (err == nil) != good {
			t.Errorf("error %v for the mode %v", err, mode)
		}
	}
	store.Dir = filepath.Join(store.Dir, "missing")
	if err := store.CheckDir(); err == nil {
		t.Error("a missing directory is good")
	}
}

func TestReport(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if report, err := store.LoadReport(); err != nil || report != (status.Report{}) {
		t.Fatalf("report %+v, %v, want an empty report", report, err)
	}
	want := status.Report{State: status.Offline, Paused: true, Checked: time.Unix(5, 0).UTC()}
	if err := store.SaveReport(want); err != nil {
		t.Fatal(err)
	}
	if report, err := store.LoadReport(); err != nil || report != want {
		t.Fatalf("report %+v, %v, want %+v", report, err, want)
	}
}

func TestCopies(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if names, err := store.Copies(); err != nil || names != nil {
		t.Fatalf("Copies() = %v, %v without copies", names, err)
	}
	usb := store.Copy("usb")
	must(t, errors.Join(usb.MakeDir(), store.Copy("b").MakeDir(), os.MkdirAll(filepath.Join(store.Dir, copiesDir, "Bad"), 0o700),
		os.WriteFile(filepath.Join(store.Dir, copiesDir, "file"), nil, 0o600)))
	if names, err := store.Copies(); err != nil || !reflect.DeepEqual(names, []string{"b", "usb"}) {
		t.Fatalf("Copies() = %v, %v", names, err)
	}
	must(t, usb.SaveDevice(replica.Device{Server: "https://one", DeviceID: "aa"}))
	if err := store.RemoveCopy("usb"); !errors.Is(err, ErrRegistered) {
		t.Fatalf("RemoveCopy() of a registered copy: %v", err)
	}
	must(t, usb.DeleteDevice())
	for _, name := range []string{"", "..", "."} {
		if err := store.RemoveCopy(name); err == nil {
			t.Fatalf("RemoveCopy(%q) is not an error", name)
		}
	}
	must(t, store.RemoveCopy("usb"))
	if _, err := os.Stat(usb.Dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the copy stays: %v", err)
	}
}

func TestUnreadableCopies(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	must(t, store.Copy("usb").MakeDir())
	if runtime.GOOS != "windows" {
		must(t, os.Chmod(filepath.Join(store.Dir, copiesDir), 0o300))
		defer func() { must(t, os.Chmod(filepath.Join(store.Dir, copiesDir), 0o700)) }()
		if _, err := store.Copies(); err == nil {
			t.Error("an unreadable directory is not an error")
		}
	}
}

func TestSaveCertificate(t *testing.T) {
	store := Store{Dir: filepath.Join(t.TempDir(), "new")}
	path, err := store.SaveCertificate([]byte("der"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	block, _ := pem.Decode(data)
	if err != nil || block == nil || block.Type != "CERTIFICATE" || string(block.Bytes) != "der" || filepath.Dir(path) != store.Dir {
		t.Errorf("%s has %q: %v", path, data, err)
	}
}

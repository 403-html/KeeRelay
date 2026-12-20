// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package devicestore

import (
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

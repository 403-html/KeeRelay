// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package dbfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newFile(t *testing.T) (Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "vault.kdbx")
	must(t, os.WriteFile(path, []byte("old"), 0o640))
	return Store{Backups: filepath.Join(dir, "backups")}, path
}

func TestReplaceKeepsABackup(t *testing.T) {
	store, path := newFile(t)
	must(t, store.Replace(replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("old")), Data: []byte("new")}))
	data, err := store.Read(path)
	must(t, err)
	if string(data) != "new" {
		t.Fatalf("data %q", data)
	}
	backups, err := filepath.Glob(filepath.Join(store.Backups, "*.kdbx"))
	must(t, err)
	if len(backups) != 1 {
		t.Fatalf("backups %v, want one", backups)
	}
	saved, err := os.ReadFile(backups[0])
	must(t, err)
	if string(saved) != "old" {
		t.Fatalf("backup %q", saved)
	}
	info, err := os.Stat(path)
	must(t, err)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v, want the old mode", info.Mode())
	}
}

func TestReplaceRefusesAChangedFile(t *testing.T) {
	store, path := newFile(t)
	err := store.Replace(replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("other")), Data: []byte("new")})
	if !errors.Is(err, replica.ErrLocalChanged) {
		t.Fatalf("error %v", err)
	}
	// The clock runs after the first check, so this is a late change.
	store.Now = func() time.Time {
		must(t, os.WriteFile(path, []byte("late"), 0o600))
		return time.Now()
	}
	err = store.Replace(replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("old")), Data: []byte("new")})
	if !errors.Is(err, replica.ErrLocalChanged) {
		t.Fatalf("error %v for a late change", err)
	}
	if data, _ := store.Read(path); string(data) != "late" {
		t.Fatalf("data %q, the late change is lost", data)
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*")); len(files) != 0 {
		t.Fatalf("temporary files %v", files)
	}
	must(t, os.Remove(path))
	if err := store.Replace(replica.Replacement{Path: path, OldSHA: "", Data: nil}); !errors.Is(err, replica.ErrLocalChanged) {
		t.Fatalf("error %v for a deleted file", err)
	}
}

func TestReplaceKeepsALink(t *testing.T) {
	store, path := newFile(t)
	link := filepath.Join(t.TempDir(), "link.kdbx")
	if err := os.Symlink(path, link); err != nil {
		t.Skip("no symbolic links:", err)
	}
	must(t, store.Replace(replica.Replacement{Path: link, OldSHA: vault.Sum([]byte("old")), Data: []byte("new")}))
	info, err := os.Lstat(link)
	must(t, err)
	if data, _ := os.ReadFile(path); string(data) != "new" || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link is gone or the file is old")
	}
}

func TestNoBackupNoReplace(t *testing.T) {
	store, path := newFile(t)
	store.Backups = filepath.Join(path, "backups")
	if err := store.Replace(replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("old")), Data: []byte("new")}); err == nil {
		t.Fatal("Replace() without a backup did not fail")
	}
	if data, _ := store.Read(path); string(data) != "old" {
		t.Fatal("Replace() without a backup replaced the file")
	}
}

func TestPrune(t *testing.T) {
	store, path := newFile(t)
	start, calls := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 0
	store.Now = func() time.Time { calls++; return start.Add(time.Duration(calls) * time.Second) }
	old := "old"
	for i := range maxBackups + 2 {
		next := fmt.Sprint(i)
		must(t, store.Replace(replica.Replacement{Path: path, OldSHA: vault.Sum([]byte(old)), Data: []byte(next)}))
		old = next
	}
	names, err := filepath.Glob(filepath.Join(store.Backups, "*"))
	must(t, err)
	if len(names) != maxBackups+1 {
		t.Fatalf("%d backups, want %d", len(names), maxBackups+1)
	}
	for i, want := range []string{"old", "1"} {
		if data, _ := os.ReadFile(names[i]); string(data) != want {
			t.Fatalf("backup %d is %q, want %q", i, data, want)
		}
	}
}

// TestExpired checks the first backup of each day.
func TestExpired(t *testing.T) {
	var names, want []string
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for day := range maxDays + 1 {
		for hour := range 2 {
			name := start.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour).Format(timeFormat)
			names = append(names, name)
			if hour == 1 {
				want = append(want, name)
			}
		}
	}
	// The last day has the most backups, so the limit of days counts.
	for second := range maxBackups {
		names = append(names, start.AddDate(0, 0, maxDays).Add(2*time.Hour+time.Duration(second)*time.Second).Format(timeFormat))
	}
	want = append(want, names[0])
	if got := expired(names, maxBackups); !slices.Equal(got, want) {
		t.Fatalf("expired %v, want %v", got, want)
	}
	if got := expired(names[:maxBackups], maxBackups); len(got) != 0 {
		t.Fatalf("expired %v of the last backups", got)
	}
}

func TestCreate(t *testing.T) {
	store, path := newFile(t)
	if err := store.Create(path, []byte("new")); !errors.Is(err, replica.ErrExists) {
		t.Fatalf("error %v for a used path", err)
	}
	must(t, os.Remove(path))
	if _, err := store.Read(path); !errors.Is(err, replica.ErrMissing) {
		t.Fatalf("error %v for a missing file", err)
	}
	must(t, store.Create(path, []byte("new")))
	if data, _ := store.Read(path); string(data) != "new" {
		t.Fatalf("data %q", data)
	}
}

func TestIdle(t *testing.T) {
	store, path := newFile(t)
	link := filepath.Join(t.TempDir(), "link.kdbx")
	must(t, os.Symlink(path, link))
	must(t, store.Idle(link))
	for _, lock := range append(LockFiles(path), LockFiles(link)...) {
		must(t, os.WriteFile(lock, nil, 0o600))
		if err := store.Idle(link); !errors.Is(err, replica.ErrBusy) {
			t.Errorf("error %v with the lock file %s", err, lock)
		}
		must(t, os.Remove(lock))
	}
}

func TestStamp(t *testing.T) {
	store, path := newFile(t)
	before := store.Stamp(path)
	if before == "" || store.Stamp(path) != before {
		t.Fatalf("stamp %q is not stable", before)
	}
	must(t, os.Chtimes(path, time.Time{}, time.Unix(1, 0)))
	if store.Stamp(path) == before {
		t.Error("the stamp did not change")
	}
	if got := store.Stamp(path + ".missing"); got != "" {
		t.Errorf("stamp %q of a missing file", got)
	}
}

// TestReceivedBackups checks that many downloads keep the other backups.
func TestReceivedBackups(t *testing.T) {
	store, path := newFile(t)
	start, calls := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 0
	store.Now = func() time.Time { calls++; return start.Add(time.Duration(calls) * time.Second) }
	old := "old"
	for i := range maxReceived + 10 {
		next := fmt.Sprint(i)
		// The first two versions are from the user.
		must(t, store.Replace(replica.Replacement{
			Path: path, OldSHA: vault.Sum([]byte(old)), Data: []byte(next), Received: i > 1,
		}))
		old = next
	}
	names, err := filepath.Glob(filepath.Join(store.Backups, "*"))
	must(t, err)
	if len(names) != maxReceived+3 {
		t.Fatalf("%d backups, want %d", len(names), maxReceived+3)
	}
	for i, want := range []string{"old", "0"} {
		if data, _ := os.ReadFile(names[i]); string(data) != want {
			t.Errorf("backup %d is %q, want %q", i, data, want)
		}
	}
}

// TestLateLockFile opens the database after the sync began.
func TestLateLockFile(t *testing.T) {
	store, path := newFile(t)
	store.Now = func() time.Time {
		must(t, os.WriteFile(LockFiles(path)[0], nil, 0o600))
		return time.Now()
	}
	replacement := replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("old")), Data: []byte("new"), WhenIdle: true}
	if err := store.Replace(replacement); !errors.Is(err, replica.ErrBusy) {
		t.Fatalf("error %v", err)
	}
	if data, _ := store.Read(path); string(data) != "old" {
		t.Fatal("the sync replaced an open database")
	}
	replacement.WhenIdle = false
	must(t, store.Replace(replacement))
}

// TestFailedReplacement checks that new tries do not fill the backups.
func TestFailedReplacement(t *testing.T) {
	store, path := newFile(t)
	replacement := replica.Replacement{Path: path, OldSHA: vault.Sum([]byte("old")), Data: []byte("new")}
	backups := func() int {
		names, err := filepath.Glob(filepath.Join(store.Backups, "*"))
		must(t, err)
		return len(names)
	}
	// Another program changes the file during the backup.
	store.Now = func() time.Time {
		must(t, os.WriteFile(path, []byte("late"), 0o600))
		return time.Now()
	}
	for range 3 {
		must(t, os.WriteFile(path, []byte("old"), 0o600))
		_ = store.Replace(replacement)
	}
	if got := backups(); got != 1 {
		t.Errorf("%d backups of the same data", got)
	}
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return
	}
	must(t, os.RemoveAll(store.Backups))
	must(t, os.WriteFile(path, []byte("old"), 0o600))
	must(t, os.Chmod(filepath.Dir(path), 0o500))
	err := store.Replace(replacement)
	must(t, os.Chmod(filepath.Dir(path), 0o700))
	if err == nil || backups() != 0 {
		t.Errorf("error %v and %d backups in a read-only directory", err, backups())
	}
}

func TestKeep(t *testing.T) {
	store, _ := newFile(t)
	must(t, store.Keep([]byte("one")))
	must(t, store.Keep([]byte("one")))
	names, err := filepath.Glob(filepath.Join(store.Backups, "*"+receivedExt))
	must(t, err)
	if len(names) != 1 {
		t.Errorf("backups %v, want one", names)
	}
}

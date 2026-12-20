// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

func TestNewReportsStoreErrors(t *testing.T) {
	cases := []struct {
		revs *memRevisions
		devs *memDevices
	}{
		{&memRevisions{recoverErr: errBoom}, &memDevices{}},
		{&memRevisions{listErr: errBoom}, &memDevices{}},
		{newMemRevisions(), &memDevices{loadErr: errBoom}},
	}
	for _, test := range cases {
		if _, err := New(Config{}, test.revs, test.devs, &recorder{}); !errors.Is(err, errBoom) {
			t.Errorf("New() error = %v", err)
		}
	}
}

func TestUploadMakesRevisions(t *testing.T) {
	fix := newFixture(t)
	device, _ := fix.register(t, "laptop")
	first := fix.mustUpload(t, device.DeviceID, "one", create())
	fix.now = fix.now.Add(time.Hour)
	second := fix.mustUpload(t, device.DeviceID, "two", after(first.Number))
	want := vault.Revision{
		Number: 2, SHA256: vault.Sum([]byte("two")), Size: 3,
		Created: fix.now, Device: device.DeviceID, Parent: 1,
	}
	if second != want {
		t.Fatalf("Upload() = %+v, want %+v", second, want)
	}
	if latest, err := fix.service.Latest(); err != nil || latest != want {
		t.Fatalf("Latest() = %+v, %v", latest, err)
	}
	if len(fix.events.revs) != 2 || fix.events.revs[1] != want {
		t.Fatalf("events = %+v", fix.events.revs)
	}
	if fix.service.Devices()[1].Base != 2 {
		t.Fatalf("base = %d, want 2", fix.service.Devices()[1].Base)
	}
}

func TestUploadRejects(t *testing.T) {
	fix := newFixture(t)
	device, _ := fix.register(t, "laptop")
	if _, err := fix.service.Upload(upload(device.DeviceID, "one", vault.Preconditions{})); !errors.Is(err, vault.ErrNoPrecondition) {
		t.Fatalf("no precondition: %v", err)
	}
	fix.mustUpload(t, device.DeviceID, "one", create())
	fix.mustUpload(t, device.DeviceID, "two", after(1))
	if _, err := fix.service.Upload(upload(device.DeviceID, "old", after(1))); !errors.Is(err, vault.ErrStale) {
		t.Fatalf("stale: %v", err)
	}
	bad := upload(device.DeviceID, "three", after(2))
	bad.Data = []byte("other")
	if _, err := fix.service.Upload(bad); !errors.Is(err, vault.ErrDigest) {
		t.Fatalf("digest: %v", err)
	}
	bad.Digest = "md5=:x:"
	if _, err := fix.service.Upload(bad); !errors.Is(err, vault.ErrBadDigest) {
		t.Fatalf("bad digest: %v", err)
	}
	fix.revisions.failWrite = true
	if _, err := fix.service.Upload(upload(device.DeviceID, "three", after(2))); !errors.Is(err, errBoom) {
		t.Fatalf("write: %v", err)
	}
	if latest, _ := fix.service.Latest(); latest.Number != 2 || len(fix.events.revs) != 2 {
		t.Fatalf("a failed write changed the vault: %+v", latest)
	}
}

func TestReadsOfAnEmptyVault(t *testing.T) {
	fix := newFixture(t)
	if _, err := fix.service.Latest(); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Latest() error = %v", err)
	}
	if _, _, err := fix.service.Download(1); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Download() error = %v", err)
	}
	if _, err := fix.service.Revision(1); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Revision() error = %v", err)
	}
}

func TestDownloadChecksTheDigest(t *testing.T) {
	fix := newFixture(t)
	fix.mustUpload(t, fix.writer, "one", create())
	rev, data, err := fix.service.Download(1)
	if err != nil || string(data) != "one" || rev.Number != 1 {
		t.Fatalf("Download() = %+v, %q, %v", rev, data, err)
	}
	fix.revisions.data[1] = []byte("bad")
	if _, _, err := fix.service.Download(1); !errors.Is(err, vault.ErrCorrupt) {
		t.Fatalf("Download() error = %v", err)
	}
	delete(fix.revisions.data, 1)
	if _, _, err := fix.service.Download(1); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Download() error = %v", err)
	}
}

func TestRestoreMakesANewRevision(t *testing.T) {
	fix := newFixture(t)
	fix.mustUpload(t, fix.writer, "one", create())
	fix.mustUpload(t, fix.writer, "two", after(1))
	rev, err := fix.service.Restore("y", 1, after(2))
	if err != nil {
		t.Fatal(err)
	}
	want := vault.Revision{
		Number: 3, SHA256: vault.Sum([]byte("one")), Size: 3, Created: fix.now,
		Device: "y", Parent: 2, RestoredFrom: 1,
	}
	if rev != want || string(fix.revisions.data[3]) != "one" {
		t.Fatalf("Restore() = %+v", rev)
	}
	if _, err := fix.service.Restore("y", 1, after(2)); !errors.Is(err, vault.ErrStale) {
		t.Fatalf("stale restore: %v", err)
	}
	if _, err := fix.service.Restore("y", 9, after(3)); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("missing restore: %v", err)
	}
}

func TestRevisionsAreSorted(t *testing.T) {
	fix := newFixture(t)
	for i := range 3 {
		data := string(rune('a' + i))
		pre := after(uint64(i))
		if i == 0 {
			pre = create()
		}
		fix.mustUpload(t, fix.writer, data, pre)
	}
	fix.service.revList = []vault.Revision{{Number: 2}, {Number: 3}, {Number: 1}}
	got := fix.service.Revisions()
	numbers := []uint64{got[0].Number, got[1].Number, got[2].Number}
	if !slices.Equal(numbers, []uint64{1, 2, 3}) {
		t.Fatalf("Revisions() = %v", numbers)
	}
	if rev, err := fix.service.Revision(2); err != nil || rev.Number != 2 {
		t.Fatalf("Revision(2) = %v, %v", rev, err)
	}
}

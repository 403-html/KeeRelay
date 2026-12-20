// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import (
	"errors"
	"maps"
	"testing"
	"time"
)

func TestETag(t *testing.T) {
	if got := (Revision{Number: 42}).ETag(); got != `"rev-42"` {
		t.Fatalf("ETag() = %s", got)
	}
}

func TestLatest(t *testing.T) {
	if _, ok := Latest(nil); ok {
		t.Fatal("Latest(nil) found a revision")
	}
	revs := []Revision{{Number: 2, SHA256: "a"}, {Number: 3}, {Number: 1}, {Number: 2, SHA256: "b"}}
	if got, ok := Latest(revs); !ok || got.Number != 3 {
		t.Fatalf("Latest() = %v, %v", got, ok)
	}
	// With the same number twice, the first one wins.
	if got, _ := Latest(revs[:1:1]); got.SHA256 != "a" {
		t.Fatalf("Latest() = %v", got)
	}
	if got, _ := Latest([]Revision{revs[0], revs[3]}); got.SHA256 != "a" {
		t.Fatalf("Latest() = %v", got)
	}
}

func TestFind(t *testing.T) {
	revs := []Revision{{Number: 1}, {Number: 2}}
	if got, err := Find(revs, 2); err != nil || got.Number != 2 {
		t.Fatalf("Find(2) = %v, %v", got, err)
	}
	if _, err := Find(revs, 3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find(3) error = %v", err)
	}
}

func TestCheckWrite(t *testing.T) {
	latest := Revision{Number: 7}
	cases := []struct {
		name   string
		exists bool
		pre    Preconditions
		want   error
	}{
		{"create", false, Preconditions{IfNoneMatch: " * "}, nil},
		{"create without header", false, Preconditions{}, ErrNoPrecondition},
		{"create with If-Match", false, Preconditions{IfMatch: `"rev-1"`, IfNoneMatch: "*"}, ErrStale},
		{"update", true, Preconditions{IfMatch: `"rev-7"`}, nil},
		{"update in a list", true, Preconditions{IfMatch: `"rev-6", "rev-7"`}, nil},
		{"update without header", true, Preconditions{IfMatch: " "}, ErrNoPrecondition},
		{"update with If-None-Match", true, Preconditions{IfMatch: `"rev-7"`, IfNoneMatch: " *"}, ErrStale},
		{"stale", true, Preconditions{IfMatch: `"rev-6"`}, ErrStale},
		{"weak", true, Preconditions{IfMatch: `W/"rev-7"`}, ErrStale},
		{"star", true, Preconditions{IfMatch: `*`}, ErrStale},
	}
	for _, test := range cases {
		if err := CheckWrite(latest, test.exists, test.pre); !errors.Is(err, test.want) || (err == nil) != (test.want == nil) {
			t.Errorf("%s: CheckWrite() = %v, want %v", test.name, err, test.want)
		}
	}
}

func TestDigest(t *testing.T) {
	sum := Sum([]byte("abc"))
	if sum != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("Sum() = %s", sum)
	}
	header := FormatDigest(sum)
	if header != "sha-256=:ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0=:" {
		t.Fatalf("FormatDigest() = %s", header)
	}
	got, err := ParseDigest(`sha-512=:AAAA:, x, sha-256 = ` + header[len("sha-256="):])
	if err != nil || got != sum {
		t.Fatalf("ParseDigest() = %s, %v", got, err)
	}
	if FormatDigest("zz") != "" {
		t.Fatal("FormatDigest() accepted bad hex")
	}
}

func TestParseDigestRejects(t *testing.T) {
	for _, header := range []string{
		"", "sha-512=:AAAA:", "sha-256=AAAA:", "sha-256=:AAAA", "sha-256=:!!:",
		"sha-256=:YWJj:",
	} {
		if _, err := ParseDigest(header); !errors.Is(err, ErrBadDigest) {
			t.Errorf("ParseDigest(%q) error = %v", header, err)
		}
	}
}

func TestMergeBases(t *testing.T) {
	revoked := time.Now()
	devices := []Device{
		{DeviceID: "a", Base: 3}, {DeviceID: "b", Base: 4, Revoked: &revoked},
		{DeviceID: "c", Base: 0}, {DeviceID: "d", Base: 3}, {DeviceID: "e", Base: 5},
	}
	want := map[uint64]bool{3: true, 5: true}
	if got := MergeBases(devices); !maps.Equal(got, want) {
		t.Fatalf("MergeBases() = %v", got)
	}
	if !devices[0].Active() || devices[1].Active() {
		t.Fatal("Active() is wrong")
	}
}

func TestCheckStorage(t *testing.T) {
	revs := []Revision{{Size: 3}, {Size: 4}}
	cases := []struct {
		size, limit int64
		want        error
	}{
		{3, 10, nil}, {4, 10, ErrFull}, {100, 0, nil}, {100, -1, nil}, {1, 8, nil},
	}
	for _, test := range cases {
		if err := CheckStorage(revs, test.size, test.limit); !errors.Is(err, test.want) || (err == nil) != (test.want == nil) {
			t.Errorf("CheckStorage(%d, %d) = %v, want %v", test.size, test.limit, err, test.want)
		}
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
)

const right, wrong = "right", "wrong"

func encoded(t *testing.T, version gkp.DatabaseOption) []byte {
	t.Helper()
	db := gkp.NewDatabase(version)
	db.Credentials = gkp.NewPasswordCredentials(right)
	var buffer bytes.Buffer
	if err := Encode(&buffer, db); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// TestCheckFindsDamage cuts a file at each position of its content.
func TestCheckFindsDamage(t *testing.T) {
	// gokeepasslib writes 36 unused bytes after the last block.
	const unused = 36
	data := encoded(t, gkp.WithDatabaseKDBXVersion40())
	if err := Check(data); err != nil {
		t.Fatal(err)
	}
	for size := range len(data) - unused {
		if err := Check(data[:size]); !errors.Is(err, replica.ErrCorrupt) {
			t.Fatalf("error %v for %d of %d bytes", err, size, len(data))
		}
	}
	changed := bytes.Clone(data)
	changed[20]++
	if err := Check(changed); !errors.Is(err, replica.ErrCorrupt) {
		t.Errorf("error %v for a changed header", err)
	}
	for _, major := range []uint16{2, 5} {
		other := bytes.Clone(data)
		binary.LittleEndian.PutUint16(other[10:], major)
		if err := Check(other); !errors.Is(err, replica.ErrCorrupt) {
			t.Errorf("error %v for version %d", err, major)
		}
	}
	if err := Check([]byte("not a KeePass database")); !errors.Is(err, replica.ErrCorrupt) {
		t.Errorf("error %v for a text file", err)
	}
}

func TestCheckVersion3(t *testing.T) {
	data := encoded(t, gkp.WithDatabaseKDBXVersion3())
	if err := Check(data); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{12, 40, len(data) - 1} {
		if err := Check(data[:size]); !errors.Is(err, replica.ErrCorrupt) {
			t.Errorf("error %v for %d bytes", err, size)
		}
	}
}

func TestUnlocker(t *testing.T) {
	for _, version := range []gkp.DatabaseOption{gkp.WithDatabaseKDBXVersion40(), gkp.WithDatabaseKDBXVersion3()} {
		data := encoded(t, version)
		answers, asks := []string{wrong, right}, 0
		unlocker := &Unlocker{Ask: func(string, int) ([]*gkp.DBCredentials, error) {
			asks++
			return []*gkp.DBCredentials{gkp.NewPasswordCredentials(answers[min(asks, len(answers))-1])}, nil
		}}
		for range 2 {
			db, err := unlocker.Open("test", data)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := unlocker.Encode(db); err != nil {
				t.Fatal(err)
			}
		}
		if asks != 2 {
			t.Errorf("%d questions, want 2", asks)
		}
		answers, asks = []string{wrong}, 0
		unlocker.known = nil
		if _, err := unlocker.Open("test", data); !errors.Is(err, replica.ErrCredentials) || asks != maxAsks {
			t.Errorf("error %v after %d questions", err, asks)
		}
	}
}

// TestUnlockerDamage changes a block. The check without a password
// cannot find this damage, but the right password does.
func TestUnlockerDamage(t *testing.T) {
	data := encoded(t, gkp.WithDatabaseKDBXVersion40())
	data[len(data)-100]++
	unlocker := &Unlocker{Ask: func(string, int) ([]*gkp.DBCredentials, error) {
		return []*gkp.DBCredentials{gkp.NewPasswordCredentials(right)}, nil
	}}
	if _, err := unlocker.Open("test", data); !errors.Is(err, replica.ErrCorrupt) {
		t.Fatalf("error %v for a damaged block", err)
	}
}

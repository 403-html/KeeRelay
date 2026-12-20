// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"errors"
	"os"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
)

// setting changes a 64-bit setting of the key derivation in a file.
func setting(t *testing.T, data []byte, name string, value uint64) []byte {
	t.Helper()
	changed := bytes.Clone(data)
	index := bytes.Index(changed, []byte("\x01\x00\x00\x00"+name+"\x08\x00\x00\x00"))
	if index < 0 {
		t.Fatalf("the file has no setting %s", name)
	}
	binary.LittleEndian.PutUint64(changed[index+9:], value)
	return changed
}

// field3 returns the value of a header field of KDBX 3.
func field3(data []byte, want byte) []byte {
	for start := 12; ; {
		end := start + 3 + int(binary.LittleEndian.Uint16(data[start+1:]))
		if data[start] == want {
			return data[start+3 : end]
		}
		start = end
	}
}

// TestKDFLimits checks that Decode refuses extreme settings before it
// uses them. The header digest comes after this check.
func TestKDFLimits(t *testing.T) {
	argon := encoded(t, gkp.WithDatabaseKDBXVersion40())
	slow := encoded(t, gkp.WithDatabaseKDBXVersion3())
	binary.LittleEndian.PutUint64(field3(slow, fieldRounds), maxRounds+1)
	for name, data := range map[string][]byte{
		"iterations": setting(t, argon, "I", 1<<32-1),
		"overflow":   setting(t, argon, "I", 1<<63),
		"memory":     setting(t, argon, "M", maxMemory+1),
		"rounds":     slow,
	} {
		_, err := Decode(bytes.NewReader(data), gkp.NewPasswordCredentials(right))
		if !errors.Is(err, replica.ErrCorrupt) || err.Error() != errLimits().Error() {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestSettings(t *testing.T) {
	const gib = 1 << 30
	for _, test := range []struct {
		settings map[string]uint64
		good     bool
	}{
		{map[string]uint64{}, true},
		{map[string]uint64{"M": gib, "I": 64, "P": maxParallelism}, true},
		{map[string]uint64{"M": gib, "I": 65}, false},
		{map[string]uint64{"P": maxParallelism + 1}, false},
		{map[string]uint64{"R": maxRounds}, true},
		{map[string]uint64{"R": maxRounds + 1}, false},
	} {
		if err := checkSettings(test.settings); (err == nil) != test.good {
			t.Errorf("%v: error %v", test.settings, err)
		}
	}
}

// TestDamagedKDF cuts the dictionary at each length. Each result must be
// an error or a valid dictionary, and never a panic.
func TestDamagedKDF(t *testing.T) {
	value := []byte("\x00\x01\x05\x01\x00\x00\x00I\x08\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
	if err := checkKDF(value, &cost{}); err != nil {
		t.Fatal(err)
	}
	for size := range len(value) - 1 {
		err := checkKDF(value[:size], &cost{})
		if (err == nil) != (size == 2) {
			t.Errorf("error %v for %d bytes", err, size)
		}
	}
	negative := bytes.Clone(value)
	copy(negative[3:], "\xff\xff\xff\xff")
	if err := checkKDF(negative, &cost{}); err == nil {
		t.Error("a negative size is good")
	}
	// The last value of two counts in the library, so both must be good.
	double := append(bytes.Clone(value[:len(value)-1]), value[2:]...)
	copy(double[12:], "\xff\xff\xff\xff\xff\xff\xff\xff")
	if err := checkKDF(double, &cost{}); err == nil {
		t.Error("the first of two values has no limit")
	}
}

// TestHeaderHash changes the stream key of KDBX 3. The password is still
// correct then, but all protected values are wrong.
func TestHeaderHash(t *testing.T) {
	const streamKey = 8
	creds := gkp.NewPasswordCredentials(right)
	data := encoded(t, gkp.WithDatabaseKDBXVersion3())
	db, err := Decode(bytes.NewReader(data), creds)
	if err != nil {
		t.Fatal(err)
	}
	db.Content.Meta.HeaderHash = ""
	if err := checkHeaderHash(db); !errors.Is(err, replica.ErrCorrupt) {
		t.Errorf("error %v without a header digest", err)
	}
	field3(data, streamKey)[0] ^= 1
	unlocker := &Unlocker{Ask: func(string, int) ([]*gkp.DBCredentials, error) {
		return []*gkp.DBCredentials{gkp.NewPasswordCredentials(wrong), creds}, nil
	}}
	if _, err := unlocker.Open("test", data); !errors.Is(err, replica.ErrCorrupt) {
		t.Errorf("error %v for a changed header", err)
	}
}

// TestStreamCipher opens KDBX 3 with ChaCha20. Its size is not a multiple
// of the AES block size.
func TestStreamCipher(t *testing.T) {
	const sample = "../../third_party/gokeepasslib/tests/kdbx4/example-chacha.kdbx"
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(data); err != nil || len(data)%aes.BlockSize == 0 {
		t.Fatalf("error %v for %d bytes", err, len(data))
	}
	if _, err := Decode(bytes.NewReader(data), gkp.NewPasswordCredentials("abcdefg12345678")); err != nil {
		t.Fatal(err)
	}
}

func TestCost(t *testing.T) {
	const mib = 1 << 20
	argon := func(memory, rounds uint64) cost {
		var total cost
		total.add(map[string]uint64{"M": memory * mib, "I": rounds})
		return total
	}
	for _, test := range []struct {
		remote, local cost
		over          bool
	}{
		{argon(64, 64), argon(64, 1), false},
		{argon(64, 65), argon(64, 1), true},
		{argon(64, 80), argon(64, 20), false},
		{argon(64, 81), argon(64, 20), true},
		{argon(256, 1), argon(1, 1), false},
		{argon(257, 1), argon(1, 1), true},
		{argon(400, 1), argon(100, 1), false},
	} {
		if got := test.remote.over(test.local); got != test.over {
			t.Errorf("%+v over %+v: %t", test.remote, test.local, got)
		}
	}
	local := encoded(t, gkp.WithDatabaseKDBXVersion3())
	slow := bytes.Clone(local)
	binary.LittleEndian.PutUint64(field3(slow, fieldRounds), maxRounds)
	unlocker := &Unlocker{}
	if err := unlocker.CheckCost(local, local); err != nil {
		t.Error(err)
	}
	if err := unlocker.CheckCost(slow, local); !errors.Is(err, replica.ErrCost) {
		t.Errorf("error %v for a slow file", err)
	}
	for _, pair := range [][2][]byte{{nil, local}, {local, nil}} {
		if err := unlocker.CheckCost(pair[0], pair[1]); !errors.Is(err, replica.ErrCorrupt) {
			t.Errorf("error %v for a damaged file", err)
		}
	}
}

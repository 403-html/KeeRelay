// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
)

// TestFilesOfOtherPrograms opens files of KeePass and KeeWeb and writes
// them again. The new file must keep the key derivation and the cipher.
func TestFilesOfOtherPrograms(t *testing.T) {
	creds, err := gkp.NewPasswordAndKeyCredentials("demo", filepath.Join("testdata", "demo.key"))
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct{ kdf, cipher []byte }{
		"Argon2":       {gkp.KdfArgon2, gkp.CipherAES},
		"Argon2id":     {gkp.KdfArgon2id, gkp.CipherAES},
		"Argon2ChaCha": {gkp.KdfArgon2, gkp.CipherChaCha20},
		"AesChaCha":    {nil, gkp.CipherChaCha20},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", name+".kdbx"))
			if err != nil {
				t.Fatal(err)
			}
			first := decoded(t, data, creds)
			var buffer bytes.Buffer
			if err := Encode(&buffer, first); err != nil {
				t.Fatal(err)
			}
			for _, db := range []*gkp.Database{first, decoded(t, buffer.Bytes(), creds)} {
				checkFormat(t, db, test.kdf, test.cipher)
			}
		})
	}
}

func decoded(t *testing.T, data []byte, creds *gkp.DBCredentials) *gkp.Database {
	t.Helper()
	db, err := Decode(bytes.NewReader(data), creds)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// checkFormat compares the settings. KDBX 3 has no ID of the function.
func checkFormat(t *testing.T, db *gkp.Database, kdf, cipher []byte) {
	t.Helper()
	headers := db.Header.FileHeaders
	if len(db.Content.Root.Groups[0].Groups) == 0 || !bytes.Equal(headers.CipherID, cipher) {
		t.Errorf("no groups or cipher %x", headers.CipherID)
	}
	if kdf != nil && !bytes.Equal(headers.KdfParameters.UUID, kdf) {
		t.Errorf("key derivation %x", headers.KdfParameters.UUID)
	}
}

// TestUnsupportedKDF must not report a wrong password. The check comes
// before the header digest, so the test does not write a new digest.
func TestUnsupportedKDF(t *testing.T) {
	unlocker := &Unlocker{Ask: func(string, int) ([]*gkp.DBCredentials, error) {
		return []*gkp.DBCredentials{gkp.NewPasswordCredentials(right)}, nil
	}}
	data := encoded(t, gkp.WithDatabaseKDBXVersion40())
	const version = "V\x04\x00\x00\x00"
	for name, change := range map[string][2]string{
		"function":      {string(gkp.KdfArgon2), strings.Repeat("x", len(gkp.KdfArgon2))},
		"version 1.0":   {version + "\x13", version + "\x10"},
		"other setting": {version, "K\x04\x00\x00\x00"},
	} {
		changed := bytes.Replace(data, []byte(change[0]), []byte(change[1]), 1)
		_, err := unlocker.Open("test", changed)
		if !errors.Is(err, replica.ErrCorrupt) || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestCheckSupported(t *testing.T) {
	for _, test := range []struct {
		name, value string
		good        bool
	}{
		{"$UUID", string(gkp.KdfArgon2), true}, {"$UUID", string(gkp.KdfArgon2id), true},
		{"$UUID", string(gkp.KdfAES3), true}, {"$UUID", string(gkp.KdfAES4), true},
		{"$UUID", "", false}, {"V", "\x13", true}, {"V", "\x10", false},
		{"K", "", true}, {"K", "x", false}, {"A", "", true}, {"A", "x", false}, {"I", "x", true},
	} {
		if err := checkSupported(test.name, []byte(test.value)); (err == nil) != test.good {
			t.Errorf("%s = %x: error %v", test.name, test.value, err)
		}
	}
}

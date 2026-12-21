package gokeepasslib

import (
	"bytes"
	"errors"
	"testing"
)

func kdfDatabase(change func(*KdfParameters)) *Database {
	db := NewDatabase(WithDatabaseKDBXVersion40())
	db.Credentials = NewPasswordCredentials("password")
	kdf := db.Header.FileHeaders.KdfParameters
	kdf.Memory, kdf.Iterations, kdf.Rounds = 64*1024, 1, 10
	change(kdf)
	return db
}

func TestKdfRoundTrip(t *testing.T) {
	keys := map[string]bool{}
	for name, id := range map[string][]byte{
		"argon2d": KdfArgon2, "argon2id": KdfArgon2id, "aes3": KdfAES3, "aes4": KdfAES4,
	} {
		t.Run(name, func(t *testing.T) {
			db := kdfDatabase(func(k *KdfParameters) { k.UUID, k.Salt = id, [32]byte{1} })
			key, err := db.getTransformedKey()
			if err != nil {
				t.Fatal(err)
			}
			keys[string(key)] = true

			buf := &bytes.Buffer{}
			if err := NewEncoder(buf).Encode(db); err != nil {
				t.Fatal(err)
			}
			got := NewDatabase()
			got.Credentials = db.Credentials
			if err := NewDecoder(buf).Decode(got); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Header.FileHeaders.KdfParameters.UUID, id) {
				t.Errorf("got ID %x, want %x", got.Header.FileHeaders.KdfParameters.UUID, id)
			}
		})
	}
	// Both AES IDs name the same function
	if len(keys) != 3 {
		t.Errorf("got %d different keys, want 3", len(keys))
	}
}

func TestKdfErrors(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*KdfParameters)
		want   error
	}{
		"unknown id":      {func(k *KdfParameters) { k.UUID = make([]byte, 16) }, ErrUnsupportedKdf},
		"missing id":      {func(k *KdfParameters) { k.UUID = nil }, ErrUnsupportedKdf},
		"version 1.0":     {func(k *KdfParameters) { k.Version = 0x10 }, ErrUnsupportedKdf},
		"secret key":      {func(k *KdfParameters) { k.SecretKey = []byte{1} }, ErrUnsupportedKdf},
		"associated data": {func(k *KdfParameters) { k.AssocData = []byte{1} }, ErrUnsupportedKdf},
		"no iterations":   {func(k *KdfParameters) { k.Iterations = 0 }, ErrCorruptedDatabase},
		"iterations":      {func(k *KdfParameters) { k.Iterations = 1<<32 + 1 }, ErrCorruptedDatabase},
		"no parallelism":  {func(k *KdfParameters) { k.Parallelism = 0 }, ErrCorruptedDatabase},
		"parallelism":     {func(k *KdfParameters) { k.Parallelism = 257 }, ErrCorruptedDatabase},
		"memory":          {func(k *KdfParameters) { k.Memory = 1 << 42 }, ErrCorruptedDatabase},
	} {
		if _, err := kdfDatabase(c.change).getTransformedKey(); !errors.Is(err, c.want) {
			t.Errorf("%s: got error %v, want %v", name, err, c.want)
		}
	}
}

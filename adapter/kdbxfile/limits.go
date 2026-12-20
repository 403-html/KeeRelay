// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"

	gkp "github.com/tobischo/gokeepasslib/v3"
)

// Header fields with the settings of the key derivation.
const (
	fieldRounds = 6
	fieldKDF    = 11
	uint64Size  = 8
)

// Limits of the key derivation. The header of a file from the server has
// no valid HMAC yet, so its settings could block the client.
const (
	maxRounds      = 1 << 30
	maxMemory      = 2 << 30
	minMemory      = 1 << 20
	maxWork        = 64 << 30
	maxParallelism = 64
)

// checkField checks the header fields with limits. A field can be there
// more than one time, so each of them must be valid.
func checkField(field uint8, value []byte) error {
	switch field {
	case fieldRounds:
		return checkRounds(number(value))
	case fieldKDF:
		return checkKDF(value)
	}
	return nil
}

// checkKDF reads the variant dictionary of KDBX 4. It takes the largest
// value of each setting.
func checkKDF(value []byte) error {
	reader := bytes.NewReader(value)
	if err := skip(reader, int64(binary.Size(uint16(0)))); err != nil {
		return err
	}
	settings := map[string]uint64{}
	for reader.Len() > 0 {
		var kind uint8
		if err := read(reader, &kind); err != nil {
			return err
		}
		if kind == 0 {
			break
		}
		name, err := takeSized(reader)
		if err != nil {
			return err
		}
		content, err := takeSized(reader)
		if err != nil {
			return err
		}
		settings[string(name)] = max(settings[string(name)], number(content))
	}
	return checkSettings(settings)
}

func checkSettings(settings map[string]uint64) error {
	memory := settings["M"]
	if memory > maxMemory || settings["P"] > maxParallelism {
		return errLimits()
	}
	if settings["I"] > maxWork/max(memory, minMemory) {
		return errLimits()
	}
	return checkRounds(settings["R"])
}

func checkRounds(rounds uint64) error {
	if rounds > maxRounds {
		return errLimits()
	}
	return nil
}

func errLimits() error {
	return corrupt("the settings of the key derivation are over the limits")
}

// takeSized returns the bytes after a size of 32 bits.
func takeSized(reader *bytes.Reader) ([]byte, error) {
	var size int32
	if err := read(reader, &size); err != nil {
		return nil, err
	}
	return take(reader, int64(size))
}

// number returns a little-endian number of 8 bytes or less. The library
// refuses a number with more bytes.
func number(value []byte) uint64 {
	var buffer [uint64Size]byte
	copy(buffer[:], value)
	return binary.LittleEndian.Uint64(buffer[:])
}

// checkHeaderHash checks the header of a KDBX 3 file. It has no HMAC, so
// a changed stream key would change all protected values.
func checkHeaderHash(db *gkp.Database) error {
	if db.Header.IsKdbx4() {
		return nil
	}
	want := sha256.Sum256(db.Header.RawData)
	if db.Content.Meta.HeaderHash != base64.StdEncoding.EncodeToString(want[:]) {
		return corrupt("the header of the KDBX 3 file is changed or has no digest. " +
			"If the file is good, save it as KDBX 4")
	}
	return nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"slices"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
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
func checkField(field uint8, value []byte, total *cost) error {
	switch field {
	case fieldRounds:
		total.add(map[string]uint64{"R": number(value)})
		return checkRounds(number(value))
	case fieldKDF:
		return checkKDF(value, total)
	}
	return nil
}

// checkKDF reads the variant dictionary of KDBX 4. It takes the largest
// value of each setting.
func checkKDF(value []byte, total *cost) error {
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
		if err := checkSupported(string(name), content); err != nil {
			return err
		}
		settings[string(name)] = max(settings[string(name)], number(content))
	}
	total.add(settings)
	return checkSettings(settings)
}

// argon2Version is Argon2 1.3. KeePass, KeePassXC and KeeWeb write it.
const argon2Version = 0x13

// functions are the key derivations of KeePass, KeePassXC and KeeWeb.
var functions = [][]byte{gkp.KdfArgon2, gkp.KdfArgon2id, gkp.KdfAES3, gkp.KdfAES4}

// checkSupported refuses a setting that the library does not have. With
// the check after the password, the user would search for a wrong one.
func checkSupported(name string, value []byte) error {
	good := true
	switch name {
	case "$UUID":
		good = slices.ContainsFunc(functions, func(id []byte) bool { return bytes.Equal(id, value) })
	case "V":
		good = number(value) == argon2Version
	case "K", "A":
		good = len(value) == 0
	}
	if !good {
		return corrupt("its key derivation is not supported. Use Argon2d, Argon2id or AES-KDF")
	}
	return nil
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

// Limits of a file from the server, if nobody started the sync. They
// compare the file with the local database, but never go below a minimum.
const (
	costFactor = 4
	freeWork   = 4 << 30
	freeMemory = 256 << 20
	// roundWork is about the work of one AES round, in bytes of Argon2.
	roundWork = 16
)

// cost is the work and the memory of a key derivation, in bytes.
type cost struct{ work, memory uint64 }

// add counts the settings. The limits keep the numbers small, and a file
// over the limits is an error anyway.
func (total *cost) add(settings map[string]uint64) {
	total.memory = max(total.memory, settings["M"])
	total.work += max(settings["M"], minMemory)*settings["I"] + settings["R"]*roundWork
}

func (total cost) over(local cost) bool {
	return total.work > max(local.work*costFactor, freeWork) ||
		total.memory > max(local.memory*costFactor, freeMemory)
}

// CheckCost implements the client.Databases port.
func (unlocker *Unlocker) CheckCost(data, local []byte) error {
	var remoteCost, localCost cost
	if err := inspect(data, &remoteCost); err != nil {
		return err
	}
	if err := inspect(local, &localCost); err != nil {
		return err
	}
	if remoteCost.over(localCost) {
		return replica.ErrCost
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

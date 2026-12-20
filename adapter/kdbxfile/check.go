// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package kdbxfile

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/replica"
)

// Layout of a KDBX file. The numbers are from the KDBX specification.
const (
	signatureOne = 0x9AA2D903
	signatureTwo = 0xB54BFB67
	version3     = 3
	version4     = 4
	hmacSize     = sha256.Size
)

// preamble is the start of each KDBX file.
type preamble struct {
	SignatureOne, SignatureTwo uint32
	Minor, Major               uint16
}

// Check finds a file that is not a KDBX file, has an unknown version, is
// truncated or has a very slow key derivation. It needs no password, so
// it cannot find all damage.
func Check(data []byte) error { return inspect(data, &cost{}) }

// inspect is Check. It also adds up the work of the key derivation.
func inspect(data []byte, total *cost) error {
	reader := bytes.NewReader(data)
	var start preamble
	if err := read(reader, &start); err != nil {
		return err
	}
	if start.SignatureOne != signatureOne || start.SignatureTwo != signatureTwo {
		return corrupt("it is not a KDBX file")
	}
	switch start.Major {
	case version3:
		return check3(reader, data, total)
	case version4:
		return check4(reader, data, total)
	}
	return corrupt(fmt.Sprintf("KDBX version %d is not supported", start.Major))
}

// check3 checks that encrypted data follows the header. ChaCha20 is a
// stream cipher, so only its data can have any size.
func check3(reader *bytes.Reader, data []byte, total *cost) error {
	if err := checkHeader[uint16](reader, total); err != nil {
		return err
	}
	stream := bytes.Contains(data[:len(data)-reader.Len()], gkp.CipherChaCha20)
	if size := reader.Len(); size == 0 || !stream && size%aes.BlockSize != 0 {
		return corrupt("the encrypted data is truncated")
	}
	return nil
}

// check4 checks the header digest and the chain of encrypted blocks.
func check4(reader *bytes.Reader, data []byte, total *cost) error {
	if err := checkHeader[uint32](reader, total); err != nil {
		return err
	}
	want := sha256.Sum256(data[:len(data)-reader.Len()])
	var digest [sha256.Size]byte
	if err := read(reader, &digest); err != nil {
		return err
	}
	if digest != want {
		return corrupt("the header digest does not match")
	}
	if err := skip(reader, hmacSize); err != nil {
		return err
	}
	// Each block takes bytes from the reader, so the loop ends.
	for reader.Len() > 0 {
		size, err := skipBlock(reader)
		if err != nil || size == 0 {
			return err
		}
	}
	return corrupt("the last block is missing")
}

func skipBlock(reader *bytes.Reader) (uint32, error) {
	if err := skip(reader, hmacSize); err != nil {
		return 0, err
	}
	var size uint32
	if err := read(reader, &size); err != nil {
		return 0, err
	}
	return size, skip(reader, int64(size))
}

// checkHeader reads the header fields. Size is the type of a field size.
func checkHeader[Size uint16 | uint32](reader *bytes.Reader, total *cost) error {
	for reader.Len() > 0 {
		var field uint8
		var size Size
		if err := read(reader, &field); err != nil {
			return err
		}
		if err := read(reader, &size); err != nil {
			return err
		}
		value, err := take(reader, int64(size))
		if err != nil {
			return err
		}
		if err := checkField(field, value, total); err != nil || field == 0 {
			return err
		}
	}
	return corrupt("the header is truncated")
}

func read(reader io.Reader, value any) error {
	if err := binary.Read(reader, binary.LittleEndian, value); err != nil {
		return corrupt("the file is truncated")
	}
	return nil
}

func skip(reader *bytes.Reader, size int64) error {
	if size > int64(reader.Len()) {
		return corrupt("the file is truncated")
	}
	_, err := reader.Seek(size, io.SeekCurrent)
	return err
}

// take returns the next bytes of the file.
func take(reader *bytes.Reader, size int64) ([]byte, error) {
	if size < 0 || size > int64(reader.Len()) {
		return nil, corrupt("the file is truncated")
	}
	value := make([]byte, size)
	return value, read(reader, value)
}

func corrupt(reason string) error {
	return fmt.Errorf("%w: %s", replica.ErrCorrupt, reason)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// digestKey is the algorithm key of SHA-256 in Content-Digest (RFC 9530).
const digestKey = "sha-256"

// Sum returns the SHA-256 digest of data as lowercase hex.
func Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// FormatDigest returns a Content-Digest value for a hex SHA-256 digest.
func FormatDigest(hexSum string) string {
	raw, err := hex.DecodeString(hexSum)
	if err != nil {
		return ""
	}
	return digestKey + "=:" + base64.StdEncoding.EncodeToString(raw) + ":"
}

// ParseDigest returns the hex SHA-256 digest in a Content-Digest value.
// It ignores the other algorithms in the value.
func ParseDigest(header string) (string, error) {
	for _, member := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(member), "=")
		if !ok || strings.TrimSpace(key) != digestKey {
			continue
		}
		return decodeDigest(strings.TrimSpace(value))
	}
	return "", ErrBadDigest
}

func decodeDigest(value string) (string, error) {
	inner, ok := strings.CutPrefix(value, ":")
	if !ok {
		return "", ErrBadDigest
	}
	inner, ok = strings.CutSuffix(inner, ":")
	if !ok {
		return "", ErrBadDigest
	}
	raw, err := base64.StdEncoding.DecodeString(inner)
	if err != nil || len(raw) != sha256.Size {
		return "", ErrBadDigest
	}
	return hex.EncodeToString(raw), nil
}

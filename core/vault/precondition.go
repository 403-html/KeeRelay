// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package vault

import "strings"

// Preconditions are the conditional headers of a write request.
type Preconditions struct {
	IfMatch     string
	IfNoneMatch string
}

// Upload is one upload of an encrypted KDBX file.
type Upload struct {
	Device        string
	Preconditions Preconditions
	// Digest is the Content-Digest header of the request.
	Digest string
	Data   []byte
}

// CheckWrite applies optimistic concurrency control to a write.
// The first write needs "If-None-Match: *". Each later write needs
// "If-Match" with the ETag of the latest revision.
func CheckWrite(latest Revision, exists bool, pre Preconditions) error {
	if !exists {
		return checkCreate(pre)
	}
	if strings.TrimSpace(pre.IfNoneMatch) == "*" {
		return ErrStale
	}
	if strings.TrimSpace(pre.IfMatch) == "" {
		return ErrNoPrecondition
	}
	if !MatchETag(pre.IfMatch, latest.ETag()) {
		return ErrStale
	}
	return nil
}

func checkCreate(pre Preconditions) error {
	if strings.TrimSpace(pre.IfMatch) != "" {
		return ErrStale
	}
	if strings.TrimSpace(pre.IfNoneMatch) != "*" {
		return ErrNoPrecondition
	}
	return nil
}

// MatchETag reports if a header with a list of ETags has etag in it.
// It uses the strong comparison, so a weak ETag never matches.
func MatchETag(header, etag string) bool {
	for _, item := range strings.Split(header, ",") {
		if strings.TrimSpace(item) == etag {
			return true
		}
	}
	return false
}

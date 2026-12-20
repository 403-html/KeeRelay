// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package vault has the domain rules of the sync server: revisions,
// devices, preconditions and digests. It does no I/O.
package vault

import (
	"errors"
	"strconv"
	"time"
)

// Errors of the vault rules. The HTTP adapter maps each to a status code.
var (
	ErrNotFound       = errors.New("not found")
	ErrStale          = errors.New("the upload does not start from the latest revision")
	ErrNoPrecondition = errors.New("the request needs If-Match or If-None-Match")
	ErrDigest         = errors.New("the SHA-256 digest does not match the data")
	ErrBadDigest      = errors.New("the request needs a Content-Digest with sha-256")
	ErrUnauthorized   = errors.New("unauthorized")
	ErrBadRequest     = errors.New("bad request")
	ErrCorrupt        = errors.New("stored data does not match its digest")
	ErrFull           = errors.New("the vault has no free storage")
)

// Revision is the metadata of one immutable, encrypted KDBX snapshot.
// The server never reads the content of the snapshot.
type Revision struct {
	Number       uint64    `json:"revision"`
	SHA256       string    `json:"sha256"`
	Size         int64     `json:"size"`
	Created      time.Time `json:"created"`
	Device       string    `json:"device"`
	Parent       uint64    `json:"parent"`
	RestoredFrom uint64    `json:"restored_from,omitempty"`
	// Mine is only in an answer to a device. It made the revision itself.
	Mine bool `json:"mine,omitempty"`
}

// ETag returns the strong entity tag of the revision, for example "rev-42".
func (rev Revision) ETag() string {
	return ETag(rev.Number)
}

// ETag returns the strong entity tag for a revision number.
func ETag(number uint64) string {
	return `"rev-` + strconv.FormatUint(number, 10) + `"`
}

// Latest returns the revision with the highest number, or false if the
// list is empty.
func Latest(revs []Revision) (Revision, bool) {
	var latest Revision
	for _, rev := range revs {
		if rev.Number > latest.Number {
			latest = rev
		}
	}
	return latest, latest.Number > 0
}

// Find returns the revision with the number, or ErrNotFound.
func Find(revs []Revision, number uint64) (Revision, error) {
	for _, rev := range revs {
		if rev.Number == number {
			return rev, nil
		}
	}
	return Revision{}, ErrNotFound
}

// CheckStorage returns ErrFull if a new revision of size bytes takes the
// revisions over limit bytes. A limit of 0 or less is no limit.
func CheckStorage(revs []Revision, size, limit int64) error {
	if limit <= 0 {
		return nil
	}
	total := size
	for _, rev := range revs {
		total += rev.Size
	}
	if total > limit {
		return ErrFull
	}
	return nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package setup has the setup string of "keerelay-server code". It has
// the server address, the code and a hash of the certificate, so a new
// device needs no copy of the certificate.
package setup

import (
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"slices"
	"strings"

	"github.com/403-html/keerelay/core/replica"
)

// Scheme starts each setup string. The server address is an https URL.
const (
	Scheme = "keerelay://"
	https  = "https://"
)

// The hash of a certificate is the start of its SHA-256 digest, in groups
// of letters. 10 bytes give 16 letters and 80 bits.
const (
	hashBytes = 10
	groupSize = 4
	separator = "-"
	// A setup string has a host and a code, and possibly a hash.
	fewestParts = 2
	mostParts   = 3
)

var letters = base32.StdEncoding.WithPadding(base32.NoPadding)

// ErrMismatch tells that the server has another certificate than the
// setup string. The device did not send the code.
var ErrMismatch = errors.New("the certificate of the server does not match the setup string. " +
	"Somebody can be between you and the server. The device did not send the code")

// String is a setup string. Hash is empty if the system of the device
// already trusts the certificate.
type String struct {
	Server, Code, Hash string
}

// Text returns the setup string, for example
// keerelay://nas.local:8443/123-456/K7Q2-M9XD-4HPA-R3TW.
func (setup String) Text() string {
	host, ok := strings.CutPrefix(strings.TrimRight(setup.Server, "/"), https)
	if !ok || !validHost(host) {
		return ""
	}
	text := Scheme + host + "/" + setup.Code
	if setup.Hash != "" {
		text += "/" + setup.Hash
	}
	return text
}

// Parse reads a setup string. ok is false for another text, for example a
// server address.
func Parse(text string) (setup String, ok bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), Scheme)
	parts := strings.Split(strings.TrimRight(rest, "/"), "/")
	if !ok || len(parts) < fewestParts || len(parts) > mostParts || !validHost(parts[0]) || parts[1] == "" {
		return String{}, false
	}
	setup = String{Server: https + parts[0], Code: parts[1]}
	if len(parts) == mostParts {
		setup.Hash = parts[2]
	}
	return setup, true
}

// validHost refuses a host with a user, a path or a query.
func validHost(host string) bool {
	return host != "" && !strings.ContainsAny(host, "@/?# ")
}

// Hash returns the hash of a certificate in DER.
func Hash(certificate []byte) string {
	digest := sha256.Sum256(certificate)
	text := letters.EncodeToString(digest[:hashBytes])
	// The loop ends by its structure, also in a mutation test.
	var groups []string
	for group := range slices.Chunk([]byte(text), groupSize) {
		groups = append(groups, string(group))
	}
	return strings.Join(groups, separator)
}

// Same compares two hashes. It ignores the case, spaces and dashes,
// because a user can type a hash.
func Same(left, right string) bool {
	plain := func(hash string) string {
		return strings.ToUpper(strings.NewReplacer(separator, "", " ", "").Replace(hash))
	}
	return left != "" && plain(left) == plain(right)
}

// Untrusted is a certificate that the system does not trust. The user
// can compare its hash with the output of "keerelay-server code".
type Untrusted struct{ Hash string }

func (Untrusted) Error() string { return replica.ErrCertificate.Error() }

// Unwrap makes an Untrusted a replica.ErrCertificate.
func (Untrusted) Unwrap() error { return replica.ErrCertificate }

// Link is what a device needs to connect. CAFile and Hash are empty if
// the system trusts the certificate.
type Link struct {
	Server, Database, Code, CAFile, Hash string
}

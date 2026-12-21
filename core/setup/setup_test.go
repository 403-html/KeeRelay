// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package setup_test

import (
	"errors"
	"testing"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/setup"
)

// hash is the hash of "certificate", from another SHA-256 and base32.
const hash = "APLG-3UEI-GXA4-UPYS"

func TestHash(t *testing.T) {
	if got := setup.Hash([]byte("certificate")); got != hash {
		t.Errorf("hash %q, want %q", got, hash)
	}
}

func TestText(t *testing.T) {
	for _, test := range []struct {
		setup setup.String
		want  string
	}{
		{setup.String{"https://nas.local:8443", "123-456", hash}, "keerelay://nas.local:8443/123-456/" + hash},
		{setup.String{"https://nas.local/", "123-456", ""}, "keerelay://nas.local/123-456"},
		{setup.String{"http://127.0.0.1:8080", "123-456", ""}, ""},
		{setup.String{"https://", "123-456", ""}, ""},
		{setup.String{"https://user@nas.local", "123-456", ""}, ""},
		{setup.String{"https://nas.local/path", "123-456", ""}, ""},
	} {
		if got := test.setup.Text(); got != test.want {
			t.Errorf("%+v: %q, want %q", test.setup, got, test.want)
		}
	}
}

func TestParse(t *testing.T) {
	for _, test := range []struct {
		text string
		want setup.String
		ok   bool
	}{
		{" keerelay://nas.local:8443/123-456/" + hash + "\n", setup.String{"https://nas.local:8443", "123-456", hash}, true},
		{"keerelay://nas.local/123-456/", setup.String{"https://nas.local", "123-456", ""}, true},
		{"KEERELAY://nas.local/123-456", setup.String{}, false},
		{"https://nas.local:8443", setup.String{}, false},
		{"keerelay://nas.local", setup.String{}, false},
		{"keerelay://nas.local//" + hash, setup.String{}, false},
		{"keerelay:///123-456", setup.String{}, false},
		{"keerelay://user@nas.local/123-456", setup.String{}, false},
		{"keerelay://nas.local/123-456/" + hash + "/more", setup.String{}, false},
		{"keer", setup.String{}, false},
	} {
		got, ok := setup.Parse(test.text)
		if got != test.want || ok != test.ok {
			t.Errorf("%q: %+v, %t", test.text, got, ok)
		}
		if ok && got.Text() == "" {
			t.Errorf("%q: no text", test.text)
		}
	}
}

func TestSame(t *testing.T) {
	for _, test := range []struct {
		left, right string
		same        bool
	}{
		{hash, hash, true},
		{"aplg 3uei gxa4 upys", hash, true},
		{"APLG3UEIGXA4UPYS", hash, true},
		{"APLG-3UEI-GXA4-UPYT", hash, false},
		{"", "", false},
	} {
		if got := setup.Same(test.left, test.right); got != test.same {
			t.Errorf("%q and %q: %t", test.left, test.right, got)
		}
	}
}

func TestUntrusted(t *testing.T) {
	var err error = setup.Untrusted{Hash: hash}
	var untrusted setup.Untrusted
	if !errors.Is(err, replica.ErrCertificate) || !errors.As(err, &untrusted) || untrusted.Hash != hash {
		t.Errorf("%v is not a certificate error with the hash", err)
	}
	if err.Error() != replica.ErrCertificate.Error() || errors.Is(err, replica.ErrLocked) {
		t.Errorf("text %q", err)
	}
}

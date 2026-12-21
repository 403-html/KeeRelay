// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPeek gets the certificate of a local test server, which the system
// does not trust. The server gets no request.
func TestPeek(t *testing.T) {
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	peeked, err := Peek(t.Context(), server.URL)
	if err != nil || !bytes.Equal(peeked.Certificate, server.Certificate().Raw) || peeked.Trusted || requests != 0 {
		t.Fatalf("peeked %d bytes, trusted %t, %d requests: %v", len(peeked.Certificate), peeked.Trusted, requests, err)
	}
	if _, err := Peek(t.Context(), "http://127.0.0.1:1"); !errors.Is(err, ErrAddress) {
		t.Errorf("http: %v", err)
	}
	server.Close()
	if _, err := Peek(t.Context(), server.URL); err == nil {
		t.Error("a closed server has a certificate")
	}
}

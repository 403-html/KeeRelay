// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

// stubVault is a Vault that fails each call with err.
type stubVault struct {
	Vault
	err error
}

func (stub stubVault) Authenticate(token string) (vault.Device, error) {
	if token != "good" {
		return vault.Device{}, vault.ErrUnauthorized
	}
	return vault.Device{DeviceID: "dev"}, nil
}

func (stub stubVault) Revision(number uint64) (vault.Revision, error) {
	return vault.Revision{Number: number}, nil
}

func (stub stubVault) Download(uint64) (vault.Revision, []byte, error) {
	return vault.Revision{}, nil, stub.err
}

func newTestAPI(err error) (*API, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	api := New(Config{
		Vault: stubVault{err: err}, Hub: NewHub(), KeepAlive: time.Hour,
		Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})
	return api, logs
}

func TestServerErrorsHideTheirText(t *testing.T) {
	api, logs := newTestAPI(errors.New("open /data/secret/path: denied"))
	request := httptest.NewRequest("GET", "/v1/revisions/1/kdbx", nil)
	request.Header.Set("Authorization", "bearer good")
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "/data") {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body)
	}
	if !strings.Contains(logs.String(), "request failed") || !strings.Contains(logs.String(), `"device":"dev"`) {
		t.Fatalf("logs = %s", logs)
	}
}

func TestCorruptDataIsAServerError(t *testing.T) {
	api, _ := newTestAPI(vault.ErrCorrupt)
	request := httptest.NewRequest("GET", "/v1/revisions/1/kdbx", nil)
	request.Header.Set("Authorization", "Bearer good")
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", recorder.Code)
	}
}

func TestBearer(t *testing.T) {
	cases := map[string]string{
		"Bearer abc": "abc", "bearer  abc ": "abc", "Basic abc": "", "Bearer": "", "": "",
	}
	for header, want := range cases {
		request := httptest.NewRequest("GET", "/", nil)
		request.Header.Set("Authorization", header)
		if got := bearer(request); got != want {
			t.Errorf("bearer(%q) = %q, want %q", header, got, want)
		}
	}
}

func TestHubKeepsOnlyTheNewestRevision(t *testing.T) {
	hub := NewHub()
	sub, ok := hub.subscribe("dev")
	if !ok {
		t.Fatal("subscribe() refused")
	}
	hub.Publish(vault.Revision{Number: 1})
	hub.Publish(vault.Revision{Number: 2})
	if rev := <-sub.revs; rev.Number != 2 {
		t.Fatalf("revision = %d, want 2", rev.Number)
	}
	other, _ := hub.subscribe("other")
	hub.Drop("dev")
	<-sub.done
	hub.Drop("dev")
	select {
	case <-other.done:
		t.Fatal("Drop() closed the stream of another device")
	default:
	}
	hub.unsubscribe(other)
	hub.Close()
	if _, ok := hub.subscribe("dev"); ok {
		t.Fatal("subscribe() after Close() was not refused")
	}
}

func TestNetwork(t *testing.T) {
	for client, want := range map[string]string{
		"10.0.0.1": "10.0.0.1", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::", "::ffff:10.0.0.1": "::ffff:10.0.0.1", "bad": "bad",
	} {
		if got := network(client); got != want {
			t.Errorf("network(%q) = %q, want %q", client, got, want)
		}
	}
}

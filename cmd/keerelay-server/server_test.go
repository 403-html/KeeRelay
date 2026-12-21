// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/403-html/keerelay/adapter/httpapi"
	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/vault"
)

// testServer is the server with real adapters on a temporary directory.
// The tests call the handler directly, without a network.
type testServer struct {
	t       *testing.T
	conf    config
	handler http.Handler
	hub     *httpapi.Hub
	logs    *bytes.Buffer
	lock    io.Closer
	service *relay.Service
}

func newTestServer(t *testing.T, dir string) *testServer {
	t.Helper()
	conf := defaultConfig()
	conf.DataDir, conf.TLS.BehindProxy, conf.MaxUpload = dir, true, 64
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	parts, err := newParts(conf, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parts.lock.Close() })
	server := &testServer{t: t, conf: conf, hub: parts.hub, logs: logs, lock: parts.lock, service: parts.service}
	server.handler = newAPI(conf, parts, logger)
	return server
}

// call is one request to the test server.
type call struct {
	method, path, token string
	header              map[string]string
	body                string
}

func (server *testServer) send(req call) *httptest.ResponseRecorder {
	request := httptest.NewRequest(req.method, req.path, strings.NewReader(req.body))
	if req.token != "" {
		request.Header.Set("Authorization", "Bearer "+req.token)
	}
	for key, value := range req.header {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	server.handler.ServeHTTP(recorder, request)
	return recorder
}

func (server *testServer) want(req call, status int) *httptest.ResponseRecorder {
	server.t.Helper()
	recorder := server.send(req)
	if recorder.Code != status {
		server.t.Fatalf("%s %s: status %d, want %d: %s", req.method, req.path, recorder.Code, status, recorder.Body)
	}
	return recorder
}

// owner is the control of the owner, as on the control socket.
func (server *testServer) owner() owner { return owner{server.service, server.hub} }

// register adds a device with a code and returns its token.
func (server *testServer) register(name string) (string, string) {
	server.t.Helper()
	recorder := server.want(call{method: "POST", path: "/v1/devices", token: server.code(),
		body: `{"name":"` + name + `"}`}, http.StatusCreated)
	var body struct {
		DeviceID string `json:"id"`
		Token    string `json:"token"`
	}
	decode(server.t, recorder, &body)
	return body.DeviceID, body.Token
}

// put uploads data with the conditional header and value.
func (server *testServer) put(token, data, condition, value string, status int) *httptest.ResponseRecorder {
	server.t.Helper()
	header := map[string]string{"Content-Digest": vault.FormatDigest(vault.Sum([]byte(data)))}
	if condition != "" {
		header[condition] = value
	}
	return server.want(call{method: "PUT", path: "/v1/vault/kdbx", token: token, header: header, body: data}, status)
}

func decode(t *testing.T, recorder *httptest.ResponseRecorder, value any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), value); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body, err)
	}
}

func TestHealth(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	recorder := server.want(call{method: "GET", path: "/healthz"}, http.StatusOK)
	if !strings.Contains(recorder.Body.String(), `"ok"`) {
		t.Fatalf("health body = %s", recorder.Body)
	}
}

func TestRegisterNeedsACode(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	recorder := server.want(call{method: "POST", path: "/v1/devices", body: `{"name":"x"}`}, http.StatusUnauthorized)
	if recorder.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("401 without WWW-Authenticate")
	}
	_, token := server.register("laptop")
	server.want(call{method: "POST", path: "/v1/devices", token: token, body: `{"name":"x"}`}, http.StatusUnauthorized)
	server.want(call{method: "GET", path: "/v1/devices", token: token}, http.StatusMethodNotAllowed)
	server.want(call{method: "DELETE", path: "/v1/devices/missing", token: token}, http.StatusNotFound)
	server.want(call{method: "POST", path: "/v1/devices", token: server.code(), body: `{"name":""}`}, http.StatusBadRequest)
	server.want(call{method: "POST", path: "/v1/devices", token: server.code(), body: `{"nam":"x"}`}, http.StatusBadRequest)
}

func TestSyncFlow(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	_, phone := server.register("phone")
	server.want(call{method: "GET", path: "/v1/vault", token: laptop}, http.StatusNotFound)
	server.want(call{method: "GET", path: "/v1/vault/kdbx", token: laptop}, http.StatusNotFound)
	server.put(laptop, "one", "", "", http.StatusPreconditionRequired)
	first := server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	if first.Header().Get("ETag") != `"rev-1"` || first.Header().Get("Location") != "/v1/revisions/1" {
		t.Fatalf("first upload headers = %v", first.Header())
	}
	server.put(phone, "two", "If-Match", `"rev-1"`, http.StatusCreated)
	server.put(laptop, "old", "If-Match", `"rev-1"`, http.StatusPreconditionFailed)
	server.put(laptop, "new", "If-None-Match", "*", http.StatusPreconditionFailed)
	latest := server.want(call{method: "GET", path: "/v1/vault", token: laptop}, http.StatusOK)
	var rev struct {
		Revision uint64
		ETag     string
		Parent   uint64
	}
	decode(t, latest, &rev)
	if rev.Revision != 2 || rev.ETag != `"rev-2"` || rev.Parent != 1 {
		t.Fatalf("latest = %+v", rev)
	}
}

func TestUploadChecks(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	header := map[string]string{"If-None-Match": "*", "Content-Digest": vault.FormatDigest(vault.Sum([]byte("one")))}
	server.want(call{method: "PUT", path: "/v1/vault/kdbx", token: laptop, header: header, body: "two"}, http.StatusUnprocessableEntity)
	delete(header, "Content-Digest")
	server.want(call{method: "PUT", path: "/v1/vault/kdbx", token: laptop, header: header, body: "two"}, http.StatusBadRequest)
	server.put(laptop, strings.Repeat("x", 65), "If-None-Match", "*", http.StatusRequestEntityTooLarge)
	server.put(laptop, strings.Repeat("x", 64), "If-None-Match", "*", http.StatusCreated)
}

func TestDownload(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	server.put(laptop, "two", "If-Match", `"rev-1"`, http.StatusCreated)
	recorder := server.want(call{method: "GET", path: "/v1/vault/kdbx", token: laptop}, http.StatusOK)
	header := recorder.Header()
	if recorder.Body.String() != "two" || header.Get("ETag") != `"rev-2"` ||
		header.Get("Content-Digest") != vault.FormatDigest(vault.Sum([]byte("two"))) ||
		header.Get("KeeRelay-Revision") != "2" {
		t.Fatalf("download = %q, %v", recorder.Body, header)
	}
	server.want(call{method: "GET", path: "/v1/vault/kdbx", token: laptop,
		header: map[string]string{"If-None-Match": `"rev-2"`}}, http.StatusNotModified)
	old := server.want(call{method: "GET", path: "/v1/revisions/1/kdbx", token: laptop}, http.StatusOK)
	if old.Body.String() != "one" {
		t.Fatalf("revision 1 = %q", old.Body)
	}
	server.want(call{method: "GET", path: "/v1/revisions/1", token: laptop}, http.StatusOK)
	server.want(call{method: "GET", path: "/v1/revisions/9", token: laptop}, http.StatusNotFound)
	server.want(call{method: "GET", path: "/v1/revisions/0", token: laptop}, http.StatusBadRequest)
	server.want(call{method: "GET", path: "/v1/revisions/x/kdbx", token: laptop}, http.StatusBadRequest)
	list := server.want(call{method: "GET", path: "/v1/revisions", token: laptop}, http.StatusOK)
	var body struct{ Revisions []struct{ Revision uint64 } }
	decode(t, list, &body)
	if len(body.Revisions) != 2 || body.Revisions[0].Revision != 1 {
		t.Fatalf("revisions = %+v", body)
	}
}

func TestRestore(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	server.put(laptop, "two", "If-Match", `"rev-1"`, http.StatusCreated)
	restore := call{method: "POST", path: "/v1/revisions/1/restore", token: laptop,
		header: map[string]string{"If-Match": `"rev-2"`}}
	recorder := server.want(restore, http.StatusCreated)
	var rev struct{ Revision, RestoredFrom uint64 }
	if err := json.Unmarshal(recorder.Body.Bytes(), &struct {
		Revision     *uint64 `json:"revision"`
		RestoredFrom *uint64 `json:"restored_from"`
	}{&rev.Revision, &rev.RestoredFrom}); err != nil {
		t.Fatal(err)
	}
	if rev.Revision != 3 || rev.RestoredFrom != 1 {
		t.Fatalf("restore = %+v", rev)
	}
	server.want(restore, http.StatusPreconditionFailed)
	restore.path = "/v1/revisions/x/restore"
	server.want(restore, http.StatusBadRequest)
	latest := server.want(call{method: "GET", path: "/v1/vault/kdbx", token: laptop}, http.StatusOK)
	if latest.Body.String() != "one" {
		t.Fatalf("latest after restore = %q", latest.Body)
	}
}

func TestBaseAndRevoke(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	phoneID, phone := server.register("phone")
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	setBase := call{method: "PUT", path: "/v1/device/base", token: phone, body: `{"revision":1}`}
	server.want(setBase, http.StatusOK)
	setBase.body = `{"revision":7}`
	server.want(setBase, http.StatusNotFound)
	setBase.body = `[`
	server.want(setBase, http.StatusBadRequest)
	self := server.want(call{method: "GET", path: "/v1/device", token: phone}, http.StatusOK)
	if !strings.Contains(self.Body.String(), `"base":1`) || !strings.Contains(self.Body.String(), `"others":1`) {
		t.Fatalf("device = %s", self.Body)
	}
	if strings.Contains(self.Body.String(), "laptop") {
		t.Fatalf("a device sees the name of another device: %s", self.Body)
	}
	if err := server.owner().Revoke(phoneID); err != nil {
		t.Fatal(err)
	}
	server.want(call{method: "GET", path: "/v1/vault", token: phone}, http.StatusUnauthorized)
}

func TestStatePersistsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	if _, err := newParts(server.conf, slog.Default()); err == nil {
		t.Fatal("a second server started on the same data directory")
	}
	if err := server.lock.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := newTestServer(t, dir)
	recorder := restarted.want(call{method: "GET", path: "/v1/vault/kdbx", token: laptop}, http.StatusOK)
	if recorder.Body.String() != "one" {
		t.Fatalf("after restart = %q", recorder.Body)
	}
	restarted.put(laptop, "two", "If-Match", `"rev-1"`, http.StatusCreated)
}

func TestLogsHaveNoSecrets(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	server.put(laptop, "secret-data", "If-None-Match", "*", http.StatusCreated)
	server.want(call{method: "GET", path: "/nothing"}, http.StatusNotFound)
	logs := server.logs.String()
	for _, secret := range []string{laptop, "secret-data"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the log has a secret: %s", logs)
		}
	}
	if !strings.Contains(logs, `"route":"PUT /v1/vault/kdbx"`) || !strings.Contains(logs, `"status":201`) {
		t.Fatalf("the log has no request line: %s", logs)
	}
}

func TestRevisionsSayWhoseTheyAre(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	_, phone := server.register("phone")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	mine := server.want(call{method: "GET", path: "/v1/vault", token: laptop}, http.StatusOK)
	theirs := server.want(call{method: "GET", path: "/v1/vault", token: phone}, http.StatusOK)
	if !strings.Contains(mine.Body.String(), `"mine":true`) || !strings.Contains(theirs.Body.String(), `"mine":false`) {
		t.Fatalf("mine = %s, theirs = %s", mine.Body, theirs.Body)
	}
	if strings.Contains(theirs.Body.String(), `"device"`) {
		t.Fatalf("a revision names the uploader: %s", theirs.Body)
	}
}

func TestFailedLoginsAreLimited(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	bad := call{method: "GET", path: "/v1/vault", token: "wrong-token"}
	for range 20 {
		server.want(bad, http.StatusUnauthorized)
	}
	blocked := server.want(bad, http.StatusTooManyRequests)
	if blocked.Header().Get("Retry-After") != "60" {
		t.Fatalf("Retry-After = %q", blocked.Header().Get("Retry-After"))
	}
	server.want(call{method: "GET", path: "/v1/vault", token: laptop}, http.StatusNotFound)
	server.want(bad, http.StatusTooManyRequests)
	server.want(call{method: "POST", path: "/v1/devices", token: server.code(), body: `{"name":"x"}`}, http.StatusTooManyRequests)
}

func TestFullStorageIs507(t *testing.T) {
	dir := t.TempDir()
	conf := defaultConfig()
	conf.DataDir, conf.TLS.BehindProxy, conf.MaxStorage = dir, true, 4
	conf.Retention.Enabled = false
	parts, err := newParts(conf, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = parts.lock.Close() })
	server := &testServer{t: t, conf: conf, hub: parts.hub, logs: &bytes.Buffer{}, lock: parts.lock, service: parts.service}
	server.handler = newAPI(conf, parts, slog.Default())
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	server.put(laptop, "two", "If-Match", `"rev-1"`, http.StatusInsufficientStorage)
}

// code returns a new code, as "keerelay-server code" does.
func (server *testServer) code() string {
	server.t.Helper()
	code, err := server.service.NewCode()
	if err != nil {
		server.t.Fatal(err)
	}
	return code.Text
}

func TestRegisterWithACode(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	code := server.code()
	add := call{method: "POST", path: "/v1/devices", token: code, body: `{"name":"phone"}`}
	server.want(add, http.StatusCreated)
	server.want(add, http.StatusUnauthorized)
	server.want(call{method: "POST", path: "/v1/code", token: laptop}, http.StatusNotFound)
	add.token, add.body = server.code(), "["
	server.want(add, http.StatusBadRequest)
	server.want(call{method: "DELETE", path: "/v1/device", token: laptop}, http.StatusNoContent)
	server.want(call{method: "GET", path: "/v1/vault", token: laptop}, http.StatusUnauthorized)
	if strings.Contains(server.logs.String(), code) {
		t.Error("the log has a code")
	}
}

// TestGuessedCodesAreLimited also blocks the address, not only the code.
func TestGuessedCodesAreLimited(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	guess := call{method: "POST", path: "/v1/devices", token: "123-456", body: `{"name":"phone"}`}
	for range 20 {
		server.want(guess, http.StatusUnauthorized)
	}
	if !strings.Contains(server.logs.String(), `"device":""`) {
		t.Errorf("logs = %s", server.logs)
	}
	server.want(guess, http.StatusTooManyRequests)
	server.want(call{method: "GET", path: "/v1/vault", token: "other"}, http.StatusTooManyRequests)
}

var errBroken = errors.New("broken")

func slogTo(out io.Writer) *slog.Logger { return slog.New(slog.NewJSONHandler(out, nil)) }

func (server *testServer) logger() *slog.Logger { return slogTo(server.logs) }

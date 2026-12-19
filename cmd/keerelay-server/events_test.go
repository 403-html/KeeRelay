// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pipeWriter is a ResponseWriter that streams the body into a pipe, so
// that the test reads the events while the handler runs.
type pipeWriter struct {
	header http.Header
	pipe   *io.PipeWriter
}

func (writer *pipeWriter) Header() http.Header { return writer.header }

func (writer *pipeWriter) Write(data []byte) (int, error) { return writer.pipe.Write(data) }

func (writer *pipeWriter) WriteHeader(int) {}

func (writer *pipeWriter) Flush() {}

// stream opens an event stream and returns a reader of its events.
func (server *testServer) stream(ctx context.Context, token string) (*bufio.Reader, chan struct{}) {
	reader, pipe := io.Pipe()
	request := httptest.NewRequestWithContext(ctx, "GET", "/v1/events", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.handler.ServeHTTP(&pipeWriter{header: http.Header{}, pipe: pipe}, request)
		_ = pipe.Close()
	}()
	return bufio.NewReader(reader), done
}

// nextEvent reads one event, up to the blank line after it.
func nextEvent(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		if line == "\n" {
			return strings.Join(lines, "")
		}
		lines = append(lines, line)
	}
}

func TestEventsSendTheLatestAndNewRevisions(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, laptop := server.register("laptop")
	server.put(laptop, "one", "If-None-Match", "*", http.StatusCreated)
	ctx, cancel := context.WithCancel(context.Background())
	reader, done := server.stream(ctx, laptop)
	first := nextEvent(t, reader)
	if !strings.HasPrefix(first, "id: 1\nevent: revision\ndata: {") {
		t.Fatalf("first event = %q", first)
	}
	server.put(laptop, "two", "If-Match", `"rev-1"`, http.StatusCreated)
	second := nextEvent(t, reader)
	if !strings.HasPrefix(second, "id: 2\n") || !strings.Contains(second, `"etag":"\"rev-2\""`) {
		t.Fatalf("second event = %q", second)
	}
	cancel()
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	<-done
}

func TestRevokeClosesTheStream(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	phoneID, phone := server.register("phone")
	reader, done := server.stream(context.Background(), phone)
	server.want(call{method: "DELETE", path: "/v1/devices/" + phoneID, token: testAdmin}, http.StatusNoContent)
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	<-done
}

func TestShutdownClosesStreams(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	_, phone := server.register("phone")
	reader, done := server.stream(context.Background(), phone)
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	server.hub.Close()
	<-done
	server.want(call{method: "GET", path: "/v1/events", token: phone}, http.StatusServiceUnavailable)
}

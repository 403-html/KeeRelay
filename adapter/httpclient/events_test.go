// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// bodyTransport returns one response with a body that the test controls.
type bodyTransport struct {
	status int
	kind   string
	body   io.ReadCloser
	seen   *http.Request
}

func (transport *bodyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.seen = request
	// The real transport also closes the body when the context ends.
	context.AfterFunc(request.Context(), func() { _ = transport.body.Close() })
	return &http.Response{
		StatusCode: transport.status, Body: transport.body, Request: request,
		Header: http.Header{"Content-Type": {transport.kind}},
	}, nil
}

func watch(ctx context.Context, t *testing.T, transport *bodyTransport) ([]uint64, error) {
	t.Helper()
	client, err := New("https://keerelay.test", testToken, transport)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []uint64
	err = client.Watch(ctx, func(number uint64) { numbers = append(numbers, number) })
	return numbers, err
}

func TestWatch(t *testing.T) {
	events := "id: 4\nevent: revision\ndata: {}\n\n: keep-alive\n\nid: 5\ndata: {}\n\nid: x\ndata: {}\n\n"
	transport := &bodyTransport{status: http.StatusOK, kind: "text/event-stream", body: io.NopCloser(strings.NewReader(events))}
	numbers, err := watch(context.Background(), t, transport)
	if !errors.Is(err, replica.ErrUnavailable) || !slices.Equal(numbers, []uint64{0, 4, 5, 0}) {
		t.Fatalf("numbers %v, %v", numbers, err)
	}
	if got := transport.seen.Header.Get("Authorization"); got != "Bearer "+testToken {
		t.Errorf("authorization %q", got)
	}
}

func TestWatchRefusesOtherResponses(t *testing.T) {
	for name, test := range map[string]struct {
		status int
		kind   string
		body   string
		events int
		want   error
	}{
		"revoked":     {http.StatusUnauthorized, "application/json", "{}", 0, vault.ErrUnauthorized},
		"redirect":    {http.StatusFound, "text/event-stream", "", 0, nil},
		"login page":  {http.StatusOK, "text/html", "<html>", 0, ErrResponse},
		"endless":     {http.StatusOK, "text/event-stream", strings.Repeat("x", maxEventLine+1), 1, replica.ErrUnavailable},
		"server stop": {http.StatusServiceUnavailable, "application/json", "{}", 0, replica.ErrUnavailable},
	} {
		numbers, err := watch(context.Background(), t, &bodyTransport{
			status: test.status, kind: test.kind, body: io.NopCloser(strings.NewReader(test.body)),
		})
		if err == nil || test.want != nil && !errors.Is(err, test.want) || len(numbers) != test.events {
			t.Errorf("%s: numbers %v, error %v", name, numbers, err)
		}
		if err != nil && strings.Contains(err.Error(), testToken) {
			t.Errorf("%s: the error has the token", name)
		}
	}
}

func TestSilentStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		go func() {
			for range 3 {
				time.Sleep(streamSilence - time.Second)
				_, _ = io.WriteString(writer, ": keep-alive\n\n")
			}
		}()
		start := time.Now()
		_, err := watch(context.Background(), t, &bodyTransport{status: http.StatusOK, kind: "text/event-stream", body: reader})
		if !errors.Is(err, replica.ErrUnavailable) {
			t.Errorf("error %v", err)
		}
		if got, want := time.Since(start), 4*streamSilence-3*time.Second; got != want {
			t.Errorf("the stream ended after %s, want %s", got, want)
		}
	})
}

func TestWatchStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, _ := io.Pipe()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := watch(ctx, t, &bodyTransport{status: http.StatusOK, kind: "text/event-stream", body: reader})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error %v", err)
		}
	})
}

// TestSilentError sends the status of an error and then no body.
func TestSilentError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, _ := io.Pipe()
		start := time.Now()
		_, err := watch(context.Background(), t, &bodyTransport{status: http.StatusBadGateway, body: reader})
		if !errors.Is(err, replica.ErrUnavailable) || time.Since(start) != streamSilence {
			t.Errorf("error %v after %s", err, time.Since(start))
		}
	})
}

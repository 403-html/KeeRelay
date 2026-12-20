// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

const testToken = "secret-device-token"

// handlerTransport calls a handler without a network.
type handlerTransport struct{ handler http.HandlerFunc }

func (transport handlerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler(recorder, request)
	return recorder.Result(), nil
}

func newClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	client, err := New("https://keerelay.test", testToken, handlerTransport{handler})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestAddress(t *testing.T) {
	for server, want := range map[string]string{
		"https://keerelay.test:8443/": "https://keerelay.test:8443",
		"http://127.0.0.1:8080":       "http://127.0.0.1:8080",
		"http://[::1]:8080":           "http://[::1]:8080",
		"http://localhost":            "http://localhost",
		"http://keerelay.test":        "",
		"http://192.168.1.2":          "",
		"https://user:pw@host":        "",
		"https://host/path":           "",
		"https://host?query":          "",
		"keerelay.test":               "",
		"ftp://localhost":             "",
		"":                            "",
	} {
		got, err := Address(server)
		if got != want || (want == "") != errors.Is(err, ErrAddress) {
			t.Errorf("Address(%q) = %q, %v, want %q", server, got, err, want)
		}
	}
}

func TestStatusErrors(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnauthorized: vault.ErrUnauthorized, http.StatusNotFound: vault.ErrNotFound,
		http.StatusPreconditionFailed: vault.ErrStale, http.StatusInsufficientStorage: vault.ErrFull,
		http.StatusServiceUnavailable: replica.ErrUnavailable, http.StatusTooManyRequests: nil,
		http.StatusFound: nil,
	} {
		client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Location", "https://other.test/")
			writer.WriteHeader(status)
			_, _ = io.WriteString(writer, `{"error":"text\u001b[31m"}`)
		})
		_, err := client.Latest(context.Background())
		if err == nil || want != nil && !errors.Is(err, want) {
			t.Errorf("status %d: error %v, want %v", status, err, want)
		}
		if want == nil && errors.Is(err, replica.ErrUnavailable) {
			t.Errorf("status %d: the client would try again", status)
		}
		if strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "\x1b") {
			t.Errorf("status %d: the error has a token or a control character", status)
		}
	}
}

func TestDownloadChecks(t *testing.T) {
	const data = "encrypted"
	for name, test := range map[string]struct {
		digest, etag, body string
		want               error
	}{
		"good":       {vault.FormatDigest(vault.Sum([]byte(data))), vault.ETag(4), data, nil},
		"bad data":   {vault.FormatDigest(vault.Sum([]byte(data))), vault.ETag(4), "changed", vault.ErrDigest},
		"no digest":  {"", vault.ETag(4), data, ErrResponse},
		"wrong etag": {vault.FormatDigest(vault.Sum([]byte(data))), vault.ETag(5), data, ErrResponse},
	} {
		client := newClient(t, func(writer http.ResponseWriter, request *http.Request) {
			if request.Header.Get("Authorization") != "Bearer "+testToken {
				t.Error("the request has no device token")
			}
			writer.Header().Set("Content-Digest", test.digest)
			writer.Header().Set("ETag", test.etag)
			_, _ = io.WriteString(writer, test.body)
		})
		got, err := client.Download(context.Background(), 4)
		if !errors.Is(err, test.want) || err == nil && string(got) != data {
			t.Errorf("%s: %q, %v, want %v", name, got, err, test.want)
		}
	}
}

func TestInvalidResponses(t *testing.T) {
	for _, body := range []string{"", "{", "{}", `{"revision":1,"sha256":"xx"}`, `[]`} {
		client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(writer, body)
		})
		ctx := context.Background()
		_, latestErr := client.Latest(ctx)
		_, uploadErr := client.Upload(ctx, vault.Upload{})
		_, _, registerErr := client.Register(ctx, "admin", "name")
		_, selfErr := client.Self(ctx, "token")
		for _, err := range []error{latestErr, uploadErr, registerErr, selfErr} {
			if !errors.Is(err, ErrResponse) {
				t.Errorf("body %q: error %v", body, err)
			}
		}
	}
}

func TestLargeResponse(t *testing.T) {
	client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(make([]byte, maxJSON+1))
	})
	if _, err := client.Latest(context.Background()); !errors.Is(err, ErrResponse) {
		t.Fatalf("error %v for a response over the limit", err)
	}
}

// pipeListener gives in-memory connections to an HTTP server.
type pipeListener struct{ conns chan net.Conn }

func (listener pipeListener) Accept() (net.Conn, error) {
	conn, ok := <-listener.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return conn, nil
}

func (listener pipeListener) Close() error   { return nil }
func (listener pipeListener) Addr() net.Addr { return &net.IPAddr{} }

// TestCertificates checks that the client refuses an unknown CA and a
// wrong host name. The TLS connection runs over a pipe in memory.
func TestCertificates(t *testing.T) {
	source := httptest.NewUnstartedServer(http.NotFoundHandler())
	listener := pipeListener{make(chan net.Conn)}
	_ = source.Listener.Close()
	source.Listener = listener
	source.Config.ErrorLog = log.New(io.Discard, "", 0)
	source.StartTLS()
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: source.Certificate().Raw})
	for name, test := range map[string]struct {
		server string
		caPEM  []byte
		want   error
	}{
		"trusted CA": {"https://example.com", caPEM, vault.ErrNotFound},
		"unknown CA": {"https://example.com", nil, ErrTLS},
		"wrong host": {"https://keerelay.test", caPEM, ErrTLS},
	} {
		transport, err := NewTransport(test.caPEM)
		if err != nil {
			t.Fatal(err)
		}
		transport.Proxy = nil
		transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
			near, far := net.Pipe()
			listener.conns <- far
			return near, nil
		}
		client, err := New(test.server, testToken, transport)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Latest(context.Background()); !errors.Is(err, test.want) {
			t.Errorf("%s: error %v, want %v", name, err, test.want)
		}
		transport.CloseIdleConnections()
		if transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 {
			t.Errorf("%s: the TLS configuration is weak", name)
		}
	}
	close(listener.conns)
	if _, err := NewTransport([]byte("junk")); !errors.Is(err, ErrCA) {
		t.Errorf("error %v for a bad CA file", err)
	}
}

type brokenTransport struct{}

func (brokenTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no route")
}

func TestNetworkErrors(t *testing.T) {
	client, err := New("https://keerelay.test", testToken, brokenTransport{})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Acknowledge(context.Background(), 1); !errors.Is(err, replica.ErrUnavailable) {
		t.Errorf("error %v, want unavailable", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Revoke(ctx, "admin", "id"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want canceled", err)
	}
}

// TestDeviceID refuses an ID that could control a terminal or a command.
func TestDeviceID(t *testing.T) {
	for id, good := range map[string]bool{
		"0a1b": true, "": false, "x\\nlist-keychains": false, "\\u001b[2J": false, "a b": false, "AB": false,
		strings.Repeat("a", 65): false,
	} {
		client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(writer, `{"id":"`+id+`","device_id":"`+id+`","token":"t","name":"n"}`)
		})
		_, selfErr := client.Self(context.Background(), testToken)
		_, _, err := client.Register(context.Background(), testToken, "n")
		if (selfErr == nil) != good || (err == nil) != good {
			t.Errorf("ID %q: errors %v and %v", id, selfErr, err)
		}
	}
}

func TestSizeLimits(t *testing.T) {
	client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Length", "268435457")
		writer.WriteHeader(http.StatusOK)
	})
	if _, err := client.Download(context.Background(), 1); !errors.Is(err, ErrResponse) || !strings.Contains(err.Error(), "too large") {
		t.Errorf("error %v for a large download", err)
	}
	if _, err := client.Upload(context.Background(), vault.Upload{Data: make([]byte, maxDatabase+1)}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("error %v for a large upload", err)
	}
}

// TestDeviceList refuses an ID that can change a dialog or a terminal.
func TestDeviceList(t *testing.T) {
	for id, want := range map[string]error{"ab12": nil, "--text=evil": ErrResponse, `ab\u001b`: ErrResponse, "": ErrResponse} {
		client := newClient(t, func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(writer, `{"devices":[{"id":"ab"},{"id":"`+id+`"}]}`)
		})
		if devices, err := client.Devices(context.Background(), "admin"); !errors.Is(err, want) || err == nil && len(devices) != 2 {
			t.Errorf("ID %q: %+v, %v", id, devices, err)
		}
	}
}

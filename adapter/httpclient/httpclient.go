// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package httpclient calls the REST API of the sync server. It always
// validates TLS certificates and never puts a token into an error.
package httpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Limits of the client.
const (
	requestTimeout = 10 * time.Minute
	headerTimeout  = 2 * time.Minute
	dialTimeout    = 15 * time.Second
	idleTimeout    = 90 * time.Second
	pingDelay      = 30 * time.Second
	pingTimeout    = 15 * time.Second
	maxJSON        = 16 << 20
	maxDatabase    = 256 << 20
	maxErrorText   = 200
)

// Errors of the configuration of the client.
var (
	ErrAddress  = errors.New("the server address must be an https URL without a path, or http on a loopback address")
	ErrCA       = errors.New("the CA file has no PEM certificate")
	ErrTLS      = errors.New("the TLS certificate of the server is not valid")
	ErrTooLarge = errors.New("the database is larger than 256 MiB")
	ErrResponse = errors.New("the server sent an invalid response")
)

// Client calls one server. Token is the device token.
type Client struct {
	base  string
	token string
	http  *http.Client
	// silence is the longest time without data on the event stream.
	silence time.Duration
}

// NewTransport returns a transport that validates certificates. caPEM
// adds certificates to the system roots. It can be empty.
func NewTransport(caPEM []byte) (*http.Transport, error) {
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(caPEM) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, ErrCA
		}
		conf.RootCAs = pool
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: dialTimeout}).DialContext,
		TLSClientConfig:       conf,
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: headerTimeout,
		IdleConnTimeout:       idleTimeout,
		// Find a dead connection, for example after the device slept.
		HTTP2: &http.HTTP2Config{SendPingTimeout: pingDelay, PingTimeout: pingTimeout},
	}, nil
}

// New returns a client for a server address. The token can be empty for
// the calls that have a token parameter.
func New(server, token string, transport http.RoundTripper) (*Client, error) {
	base, err := Address(server)
	if err != nil {
		return nil, err
	}
	return &Client{base: base, token: token, silence: streamSilence, http: &http.Client{
		Transport: transport, Timeout: requestTimeout,
		// A redirect could send the token or the database elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Address checks a server address and returns it without a last slash.
func Address(server string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", ErrAddress
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", ErrAddress
	}
	if parsed.Scheme == "https" || parsed.Scheme == "http" && loopback(parsed.Hostname()) {
		return parsed.String(), nil
	}
	return "", ErrAddress
}

func loopback(host string) bool {
	addr := net.ParseIP(host)
	return host == "localhost" || addr != nil && addr.IsLoopback()
}

// call is one request to the API.
type call struct {
	method, path, token string
	header              map[string]string
	body                []byte
	// limit is the largest response body, in bytes.
	limit int64
}

// send sends a request. It returns the response body of a 2xx status and
// an error for each other status.
func (client *Client) send(ctx context.Context, req call) ([]byte, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, req.method, client.base+req.path, bytes.NewReader(req.body))
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+req.token)
	for key, value := range req.header {
		request.Header.Set(key, value)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, nil, transportError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.ContentLength > req.limit {
		return nil, nil, fmt.Errorf("%w: the response is too large", ErrResponse)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, req.limit+1))
	if err != nil {
		return nil, nil, transportError(ctx, err)
	}
	if int64(len(body)) > req.limit {
		return nil, nil, fmt.Errorf("%w: the response is too large", ErrResponse)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, nil, statusError(response.StatusCode, body)
	}
	return body, response.Header, nil
}

func (client *Client) json(ctx context.Context, req call, value any) error {
	req.limit = maxJSON
	body, _, err := client.send(ctx, req)
	if err != nil || value == nil {
		return err
	}
	if err := json.Unmarshal(body, value); err != nil {
		return ErrResponse
	}
	return nil
}

// transportError marks a network failure as a failure to try again. A
// bad certificate does not get better with a second request.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var invalid *tls.CertificateVerificationError
	if errors.As(err, &invalid) {
		return fmt.Errorf("%w: %w", ErrTLS, invalid)
	}
	return fmt.Errorf("%w: %w", replica.ErrUnavailable, err)
}

// errorOf maps the status codes of the API to the errors of the rules.
var errorOf = map[int]error{
	http.StatusUnauthorized:        vault.ErrUnauthorized,
	http.StatusNotFound:            vault.ErrNotFound,
	http.StatusPreconditionFailed:  vault.ErrStale,
	http.StatusInsufficientStorage: vault.ErrFull,
	// The data changed on its way to the server. Send it again.
	http.StatusUnprocessableEntity: replica.ErrUnavailable,
	http.StatusInternalServerError: replica.ErrUnavailable,
	http.StatusBadGateway:          replica.ErrUnavailable,
	http.StatusServiceUnavailable:  replica.ErrUnavailable,
	http.StatusGatewayTimeout:      replica.ErrUnavailable,
}

func statusError(status int, body []byte) error {
	if err, ok := errorOf[status]; ok {
		return fmt.Errorf("server status %d: %w", status, err)
	}
	var message struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &message)
	text := message.Error[:min(len(message.Error), maxErrorText)]
	return fmt.Errorf("server status %d: %q", status, text)
}

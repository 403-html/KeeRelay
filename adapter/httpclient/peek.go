// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
)

// ErrNoCertificate tells that the server did not send a certificate.
var ErrNoCertificate = errors.New("the server sent no certificate")

// Peeked is the certificate of a server. Trusted is true if the system
// trusts it for the host name of the server.
type Peeked struct {
	Certificate []byte
	Trusted     bool
}

// Peek returns the certificate of an https server. It sends nothing over
// the connection, so it is safe before the device trusts the server.
func Peek(ctx context.Context, server string) (Peeked, error) {
	base, err := Address(server)
	if err != nil {
		return Peeked{}, err
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" {
		return Peeked{}, ErrAddress
	}
	host := parsed.Host
	if parsed.Port() == "" {
		host = net.JoinHostPort(parsed.Hostname(), "443")
	}
	var peeked Peeked
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: dialTimeout}, Config: &tls.Config{
		MinVersion: tls.VersionTLS12, ServerName: parsed.Hostname(),
		// VerifyConnection checks the certificate itself, and the
		// connection never carries data.
		InsecureSkipVerify: true, //nolint:gosec // see the comment above
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return ErrNoCertificate
			}
			peeked.Certificate = state.PeerCertificates[0].Raw
			peeked.Trusted = trusted(state, parsed.Hostname())
			return nil
		},
	}}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return Peeked{}, transportError(ctx, err)
	}
	_ = conn.Close()
	return peeked, nil
}

// trusted checks the chain with the system roots, as a normal connection.
func trusted(state tls.ConnectionState, host string) bool {
	intermediates := x509.NewCertPool()
	for _, certificate := range state.PeerCertificates[1:] {
		intermediates.AddCert(certificate)
	}
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: intermediates})
	return err == nil
}

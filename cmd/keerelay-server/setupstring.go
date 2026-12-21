// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/vault"
)

// errNoCertificate tells that the certificate file has no certificate.
var errNoCertificate = errors.New("tls.cert_file has no PEM certificate")

// printCode shows a code and the setup string for it. The code works
// also if the setup string is not possible.
func printCode(out io.Writer, conf config, code vault.Code) {
	_, _ = fmt.Fprintf(out, "Code:         %s\nValid until:  %s, for one device\n",
		code.Text, code.Expires.Format(timeLayout+" MST"))
	certificate, err := readCertificate(conf)
	if err != nil {
		_, _ = fmt.Fprintf(out, "\nThere is no setup string: %v\n", err)
		return
	}
	typed := setup.String{Server: publicURL(conf, certificate), Code: code.Text}
	if certificate != nil {
		typed.Hash = setup.Hash(certificate.Raw)
		_, _ = fmt.Fprintf(out, "Certificate:  %s\n", typed.Hash)
	}
	if text := typed.Text(); text != "" {
		_, _ = fmt.Fprintf(out, "\nSetup string, paste it into the tray of the device:\n%s\n", text)
		return
	}
	_, _ = fmt.Fprintln(out, "\nSet public_url in the settings to also get a setup string.")
}

// readCertificate returns the certificate of the server, or nil behind a
// proxy. The proxy has its own certificate.
func readCertificate(conf config) (*x509.Certificate, error) {
	if conf.TLS.BehindProxy || conf.TLS.CertFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(conf.TLS.CertFile)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errNoCertificate
	}
	return x509.ParseCertificate(block.Bytes)
}

// publicURL is public_url, or else the first name of the certificate with
// the port of listen. The port can differ in Docker, so public_url wins.
func publicURL(conf config, certificate *x509.Certificate) string {
	if conf.PublicURL != "" || certificate == nil {
		return conf.PublicURL
	}
	host := ""
	if len(certificate.DNSNames) > 0 {
		host = certificate.DNSNames[0]
	} else if len(certificate.IPAddresses) > 0 {
		host = certificate.IPAddresses[0].String()
	}
	_, port, err := net.SplitHostPort(conf.listenAddress())
	if host == "" || err != nil {
		return ""
	}
	return "https://" + net.JoinHostPort(host, port)
}

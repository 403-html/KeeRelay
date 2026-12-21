// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/vault"
)

// certificate writes a self-signed certificate and returns its path and
// its DER.
func certificate(t *testing.T, names []string, addresses []net.IP) (string, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), DNSNames: names, IPAddresses: addresses,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, der
}

func TestSetupString(t *testing.T) {
	named, namedDER := certificate(t, []string{"nas.test", "other.test"}, nil)
	numbered, numberedDER := certificate(t, nil, []net.IP{net.ParseIP("192.0.2.7")})
	nameless, _ := certificate(t, nil, nil)
	code := vault.Code{Text: "123-456", Expires: time.Now()}
	withCert := func(path string) tlsConfig { return tlsConfig{CertFile: path, KeyFile: path} }
	for _, test := range []struct {
		conf config
		want string
	}{
		{config{TLS: withCert(named)}, "keerelay://nas.test:8443/123-456/" + setup.Hash(namedDER)},
		{config{Listen: ":9000", TLS: withCert(numbered)}, "keerelay://192.0.2.7:9000/123-456/" + setup.Hash(numberedDER)},
		{config{PublicURL: "https://keys.test", TLS: withCert(named)}, "keerelay://keys.test/123-456/" + setup.Hash(namedDER)},
		{config{PublicURL: "https://keys.test", TLS: tlsConfig{BehindProxy: true}}, "keerelay://keys.test/123-456\n"},
		{config{TLS: tlsConfig{BehindProxy: true}}, "Set public_url"},
		{config{TLS: withCert(nameless)}, "Set public_url"},
		{config{TLS: withCert(named + ".missing")}, "There is no setup string"},
		{config{TLS: withCert(os.Args[0])}, "has no PEM certificate"},
	} {
		var out bytes.Buffer
		printCode(&out, test.conf, code)
		if !strings.Contains(out.String(), test.want) || !strings.HasPrefix(out.String(), "Code:         123-456\n") {
			t.Errorf("%+v:\n%s\nwant %q", test.conf, out.String(), test.want)
		}
	}
}

// TestPublicURL refuses an address that is not good for a setup string.
func TestPublicURL(t *testing.T) {
	for _, address := range []string{"http://nas.test", "https://nas.test/keerelay", "nas.test"} {
		conf := defaultConfig()
		conf.PublicURL, conf.TLS.BehindProxy = address, true
		if err := conf.validate(); err == nil || !strings.Contains(err.Error(), "public_url") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/setup"
)

// certConfig writes settings with a certificate in dir.
func certConfig(t *testing.T) (path, dir string) {
	dir = t.TempDir()
	path = filepath.Join(dir, "keerelay.yaml")
	text := "data_dir: " + dir + "\ntls:\n  cert_file: " + filepath.Join(dir, "cert.pem") +
		"\n  key_file: " + filepath.Join(dir, "key.pem") + "\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

// TestCertificate makes a key pair that TLS can use, for the hosts.
func TestCertificate(t *testing.T) {
	path, dir := certConfig(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := makeCertificate(path, " nas.local, 192.168.1.5 ,", 2, false, &out, now); err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	leaf := pair.Leaf
	names := fmt.Sprint(leaf.Subject.CommonName, leaf.DNSNames, leaf.IPAddresses)
	if names != "nas.local[nas.local] [192.168.1.5]" {
		t.Errorf("names %s", names)
	}
	if !leaf.NotAfter.Equal(now.Add(2*day)) || !leaf.NotBefore.Before(now) {
		t.Errorf("valid from %v until %v", leaf.NotBefore, leaf.NotAfter)
	}
	text := out.String()
	if !strings.Contains(text, "Certificate:  "+setup.Hash(leaf.Raw)+"\n") ||
		!strings.Contains(text, "Valid until:  2026-12-23 12:00 UTC") {
		t.Errorf("output:\n%s", text)
	}
	checkPrivate(t, dir)
}

// checkPrivate checks that only the owner can read the two files.
func checkPrivate(t *testing.T, dir string) {
	for _, name := range []string{"cert.pem", "key.pem"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
}

// TestCertificateExists keeps a certificate without -force.
func TestCertificateExists(t *testing.T) {
	path, dir := certConfig(t)
	now := time.Now()
	if err := makeCertificate(path, "nas.local", 1, false, &bytes.Buffer{}, now); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(filepath.Join(dir, "cert.pem"))
	err := makeCertificate(path, "nas.local", 1, false, &bytes.Buffer{}, now)
	if err == nil || !strings.Contains(err.Error(), "-force") {
		t.Errorf("second cert: %v", err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "cert.pem")); !bytes.Equal(kept, old) {
		t.Error("cert without -force changed the file")
	}
	if err := makeCertificate(path, "nas.local", 1, true, &bytes.Buffer{}, now); err != nil {
		t.Fatal(err)
	}
	if fresh, _ := os.ReadFile(filepath.Join(dir, "cert.pem")); bytes.Equal(fresh, old) {
		t.Error("cert -force kept the old file")
	}
}

// TestCertificateNeeds refuses wrong arguments and settings.
func TestCertificateNeeds(t *testing.T) {
	path, _ := certConfig(t)
	proxy := filepath.Join(t.TempDir(), "proxy.yaml")
	if err := os.WriteFile(proxy, []byte("tls:\n  behind_proxy: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path, hosts string
		days        int
		want        string
	}{
		{path, " , ", 1, "-host"},
		{path, "nas.local", 0, "-days"},
		{proxy, "nas.local", 1, "tls.cert_file"},
		{filepath.Join(t.TempDir(), "none.yaml"), "nas.local", 1, "none.yaml"},
	} {
		err := makeCertificate(test.path, test.hosts, test.days, false, &bytes.Buffer{}, time.Now())
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q %d: %v, want %q", test.hosts, test.days, err, test.want)
		}
	}
	if code := runCert([]string{"-host"}, &bytes.Buffer{}, func(string) string { return path }, time.Now()); code != exitError {
		t.Errorf("bad flag: exit %d", code)
	}
}

// TestNoCertificate tells how to make the missing certificate.
func TestNoCertificate(t *testing.T) {
	path, _ := certConfig(t)
	var out bytes.Buffer
	if code := run([]string{"-config", path}, &out); code != exitError ||
		!strings.Contains(out.String(), `keerelay-server cert -host`) {
		t.Errorf("exit %d: %s", code, out.String())
	}
	if code := run([]string{"cert", "-config", path, "-host", "localhost"}, &out); code != exitOK {
		t.Errorf("cert: exit %d", code)
	}
}

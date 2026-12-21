// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"strings"
	"time"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/core/setup"
)

// Settings of a certificate that the server makes.
const (
	defaultDays = 3650
	serialBits  = 128
	day         = 24 * time.Hour
)

// errFileExists stops cert from replacing a certificate by mistake.
var errFileExists = errors.New("the file exists. A new certificate needs a new setup string " +
	"on each device. Add -force to replace it")

// runCert runs "keerelay-server cert". It makes a self-signed
// certificate at tls.cert_file and its key at tls.key_file.
func runCert(args []string, out io.Writer, getenv func(string) string, now time.Time) int {
	flags := flag.NewFlagSet("keerelay-server cert", flag.ContinueOnError)
	path := flags.String("config", getenv("KEERELAY_CONFIG"), "YAML configuration file")
	hosts := flags.String("host", "", "names or IP addresses of the server, with commas, for example nas.local")
	days := flags.Int("days", defaultDays, "days until the certificate expires")
	force := flags.Bool("force", false, "replace the certificate and the key")
	if err := flags.Parse(args); err != nil {
		return exitError
	}
	err := makeCertificate(*path, *hosts, *days, *force, out, now)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "cert:", err)
		return exitError
	}
	return exitOK
}

func makeCertificate(path, hosts string, days int, force bool, out io.Writer, now time.Time) error {
	conf, err := loadConfig(path)
	if err != nil {
		return err
	}
	tls, names := conf.TLS, splitHosts(hosts)
	if err := checkCert(tls, names, days, force); err != nil {
		return err
	}
	der, key, err := selfSigned(names, now, time.Duration(days)*day)
	if err != nil {
		return err
	}
	if err := writePEM(tls.KeyFile, "PRIVATE KEY", key); err != nil {
		return err
	}
	if err := writePEM(tls.CertFile, "CERTIFICATE", der); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Certificate:  %s\nValid until:  %s\nFile:         %s\n"+
		"\nStart or restart the server. Then run \"keerelay-server code\".\n",
		setup.Hash(der), now.Add(time.Duration(days)*day).UTC().Format(timeLayout+" MST"), tls.CertFile)
	return nil
}

func checkCert(tls tlsConfig, names []string, days int, force bool) error {
	switch {
	case tls.CertFile == "":
		return errors.New("set tls.cert_file and tls.key_file in the settings")
	case len(names) == 0:
		return errors.New("-host is necessary, for example -host nas.local")
	case days <= 0:
		return errors.New("-days must be more than 0")
	case !force && (exists(tls.CertFile) || exists(tls.KeyFile)):
		return fmt.Errorf("%s or %s: %w", tls.CertFile, tls.KeyFile, errFileExists)
	}
	return nil
}

// splitHosts returns the names in a list with commas.
func splitHosts(hosts string) []string {
	var names []string
	for _, host := range strings.Split(hosts, ",") {
		if host = strings.TrimSpace(host); host != "" {
			names = append(names, host)
		}
	}
	return names
}

// selfSigned makes a certificate for the hosts and its PKCS #8 key.
func selfSigned(hosts []string, now time.Time, valid time.Duration) (der, key []byte, err error) {
	template := x509.Certificate{
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(valid),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, host := range hosts {
		if addr := net.ParseIP(host); addr != nil {
			template.IPAddresses = append(template.IPAddresses, addr)
		} else {
			template.DNSNames = append(template.DNSNames, host)
		}
	}
	template.Subject = pkix.Name{CommonName: hosts[0]}
	if template.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits)); err != nil {
		return nil, nil, err
	}
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	if der, err = x509.CreateCertificate(rand.Reader, &template, &template, &private.PublicKey, private); err != nil {
		return nil, nil, err
	}
	key, err = x509.MarshalPKCS8PrivateKey(private)
	return der, key, err
}

// writePEM writes a file that only the owner can read.
func writePEM(path, kind string, data []byte) error {
	return atomicfile.Write(path, func(out io.Writer) error {
		return pem.Encode(out, &pem.Block{Type: kind, Bytes: data})
	})
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

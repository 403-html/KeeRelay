// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keerelay.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	path := writeConfig(t, `
listen: ":8080"
data_dir: /srv/keerelay
tls:
  behind_proxy: true
retention:
  enabled: true
  recent: 5
  daily: 7
  weekly: 4
  monthly: 12
  yearly: 3
  timezone: Europe/Warsaw
  cleanup_interval: 12h
  protect_merge_bases: false
`)
	conf, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Listen != ":8080" || conf.DataDir != "/srv/keerelay" || conf.MaxUpload != defaultMaxUpload {
		t.Fatalf("config = %+v", conf)
	}
	if conf.Retention.CleanupInterval != 12*time.Hour || conf.Retention.ProtectMergeBases {
		t.Fatalf("retention = %+v", conf.Retention)
	}
	ret, err := conf.relayRetention()
	if err != nil || ret.Policy.Recent != 5 || ret.Policy.Location.String() != "Europe/Warsaw" {
		t.Fatalf("relayRetention() = %+v, %v", ret, err)
	}
}

func TestLoadConfigRejects(t *testing.T) {
	cases := map[string]string{
		"no TLS":        "listen: ':1'",
		"half TLS":      "tls: {cert_file: a.pem, behind_proxy: true}",
		"unknown key":   "tls: {behind_proxy: true}\nlisten_on: x",
		"bad size":      "tls: {behind_proxy: true}\nmax_upload_size: 0",
		"bad storage":   "tls: {behind_proxy: true}\nmax_storage_size: -1",
		"bad transfers": "tls: {behind_proxy: true}\nmax_transfers: 0",
		"bad interval":  "tls: {behind_proxy: true}\nretention: {cleanup_interval: 0s}",
		"negative tier": "tls: {behind_proxy: true}\nretention: {daily: -1}",
		"bad zone":      "tls: {behind_proxy: true}\nretention: {timezone: Mars/Base}",
		"bad yaml":      "tls: [",
	}
	for name, text := range cases {
		if _, err := loadConfig(writeConfig(t, text)); err == nil {
			t.Errorf("%s: loadConfig() accepted %q", name, text)
		}
	}
	if _, err := loadConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("loadConfig() accepted a missing file")
	}
	if _, err := loadConfig(""); err == nil {
		t.Error("the defaults have no TLS and must not pass")
	}
	if _, err := loadConfig(writeConfig(t, "")); err == nil {
		t.Error("an empty file gives the defaults, which must not pass")
	}
}

func TestAdminToken(t *testing.T) {
	long := strings.Repeat("k", minAdminToken)
	env := map[string]string{envAdminToken: " " + long + "\n"}
	if token, err := adminToken(func(key string) string { return env[key] }); err != nil || token != long {
		t.Fatalf("adminToken() = %q, %v", token, err)
	}
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(long+"-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env[envAdminFile] = file
	if token, _ := adminToken(func(key string) string { return env[key] }); token != long+"-file" {
		t.Fatalf("adminToken() from a file = %q", token)
	}
	env = map[string]string{envAdminToken: "short"}
	if _, err := adminToken(func(key string) string { return env[key] }); err == nil {
		t.Fatal("adminToken() accepted a short token")
	}
	env = map[string]string{envAdminFile: filepath.Join(t.TempDir(), "missing")}
	if _, err := adminToken(func(key string) string { return env[key] }); err == nil {
		t.Fatal("adminToken() accepted a missing file")
	}
	if token, err := adminToken(func(string) string { return "" }); token != "" || err != nil {
		t.Fatalf("adminToken() without a token = %q, %v", token, err)
	}
}

// roundTrip is an http.RoundTripper from a function, without a network.
type roundTrip func(*http.Request) (*http.Response, error)

func (call roundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return call(request)
}

func respond(status int) roundTrip {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	}
}

func TestHealthCommand(t *testing.T) {
	if code := health(nil, respond(http.StatusOK)); code != exitOK {
		t.Fatalf("healthy: exit %d", code)
	}
	if code := health(nil, respond(http.StatusServiceUnavailable)); code != exitError {
		t.Fatalf("unhealthy: exit %d", code)
	}
	failing := roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("refused") })
	if code := health(nil, failing); code != exitError {
		t.Fatalf("no server: exit %d", code)
	}
	if code := health([]string{"-insecure", "-url", "https://example.com/healthz"}, failing); code != exitError {
		t.Fatalf("insecure to a remote host: exit %d", code)
	}
	if code := health([]string{"-bad"}, failing); code != exitError {
		t.Fatalf("bad flag: exit %d", code)
	}
}

func TestLoopback(t *testing.T) {
	cases := map[string]bool{
		"https://127.0.0.1:8443/healthz": true, "https://[::1]/healthz": true,
		"https://localhost/healthz": true, "https://10.0.0.1/healthz": false,
		"https://example.com/": false, "://bad": false,
	}
	for target, want := range cases {
		if loopback(target) != want {
			t.Errorf("loopback(%q) = %v", target, !want)
		}
	}
}

func TestRunRejectsABadConfig(t *testing.T) {
	var out strings.Builder
	if code := run([]string{"-config", filepath.Join(t.TempDir(), "missing.yaml")}, &out); code != exitError {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "server stopped") {
		t.Fatalf("log = %s", out.String())
	}
	if code := run([]string{"-unknown"}, &out); code != exitError {
		t.Fatalf("exit %d", code)
	}
}

func TestListenAddress(t *testing.T) {
	conf := defaultConfig()
	conf.TLS.BehindProxy = true
	if conf.listenAddress() != "127.0.0.1:8080" || conf.plainOnNetwork() {
		t.Fatalf("proxy default = %s", conf.listenAddress())
	}
	conf.TLS.CertFile = "cert.pem"
	if conf.listenAddress() != ":8443" || conf.plainOnNetwork() {
		t.Fatalf("TLS default = %s", conf.listenAddress())
	}
	conf.TLS.CertFile = ""
	cases := map[string]bool{
		":8080": true, "0.0.0.0:8080": true, "10.0.0.2:8080": true, "bad": true,
		"localhost:8080": false, "[::1]:8080": false, "127.0.0.1:9000": false,
	}
	for listen, want := range cases {
		conf.Listen = listen
		if conf.plainOnNetwork() != want {
			t.Errorf("plainOnNetwork(%q) = %v", listen, !want)
		}
	}
}

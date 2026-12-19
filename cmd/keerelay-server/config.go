// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	// The Docker image has no time zone files, so embed them.
	_ "time/tzdata"

	"go.yaml.in/yaml/v3"

	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/retention"
)

// Default values of the configuration.
const (
	defaultListen    = ":8443"
	defaultProxyAddr = "127.0.0.1:8080"
	defaultStorage   = 10 << 30
	defaultTransfers = 4
	defaultDataDir   = "/data"
	defaultMaxUpload = 64 << 20
	defaultInterval  = 24 * time.Hour
	minAdminToken    = 32
	envAdminToken    = "KEERELAY_ADMIN_TOKEN"
	envAdminFile     = "KEERELAY_ADMIN_TOKEN_FILE"
)

// config is the YAML configuration file of the server.
type config struct {
	Listen    string `yaml:"listen"`
	DataDir   string `yaml:"data_dir"`
	MaxUpload int64  `yaml:"max_upload_size"`
	// MaxStorage limits the total size of all revisions. 0 is no limit.
	MaxStorage   int64           `yaml:"max_storage_size"`
	MaxTransfers int             `yaml:"max_transfers"`
	TLS          tlsConfig       `yaml:"tls"`
	Retention    retentionConfig `yaml:"retention"`
}

// tlsConfig turns on HTTPS. BehindProxy serves plain HTTP for a reverse
// proxy that terminates TLS.
type tlsConfig struct {
	CertFile    string `yaml:"cert_file"`
	KeyFile     string `yaml:"key_file"`
	BehindProxy bool   `yaml:"behind_proxy"`
}

type retentionConfig struct {
	Enabled           bool          `yaml:"enabled"`
	Recent            int           `yaml:"recent"`
	Daily             int           `yaml:"daily"`
	Weekly            int           `yaml:"weekly"`
	Monthly           int           `yaml:"monthly"`
	Yearly            int           `yaml:"yearly"`
	Timezone          string        `yaml:"timezone"`
	CleanupInterval   time.Duration `yaml:"cleanup_interval"`
	ProtectMergeBases bool          `yaml:"protect_merge_bases"`
}

func defaultConfig() config {
	policy := retention.Default()
	return config{
		DataDir: defaultDataDir, MaxUpload: defaultMaxUpload,
		MaxStorage: defaultStorage, MaxTransfers: defaultTransfers,
		Retention: retentionConfig{
			Enabled: true, Recent: policy.Recent, Daily: policy.Daily,
			Weekly: policy.Weekly, Monthly: policy.Monthly, Yearly: policy.Yearly,
			Timezone: "UTC", CleanupInterval: defaultInterval, ProtectMergeBases: true,
		},
	}
}

// loadConfig reads the file over the defaults. An empty path gives the
// defaults. An unknown key is an error, so that a typo is not lost.
func loadConfig(path string) (config, error) {
	conf := defaultConfig()
	if path == "" {
		return conf, conf.validate()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return conf, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&conf); err != nil && !errors.Is(err, io.EOF) {
		return conf, fmt.Errorf("%s: %w", path, err)
	}
	return conf, conf.validate()
}

func (conf config) validate() error {
	tls := conf.TLS
	switch {
	case conf.MaxUpload <= 0:
		return errors.New("max_upload_size must be more than 0")
	case conf.MaxStorage < 0 || conf.MaxTransfers <= 0:
		return errors.New("max_storage_size must not be negative, max_transfers must be more than 0")
	case (tls.CertFile == "") != (tls.KeyFile == ""):
		return errors.New("tls needs both cert_file and key_file")
	case tls.CertFile == "" && !tls.BehindProxy:
		return errors.New("set tls.cert_file and tls.key_file, or tls.behind_proxy: true")
	case conf.Retention.CleanupInterval <= 0:
		return errors.New("retention.cleanup_interval must be more than 0")
	}
	return conf.checkTiers()
}

func (conf config) checkTiers() error {
	ret := conf.Retention
	for _, count := range []int{ret.Recent, ret.Daily, ret.Weekly, ret.Monthly, ret.Yearly} {
		if count < 0 {
			return errors.New("a retention tier must not be negative")
		}
	}
	_, err := time.LoadLocation(ret.Timezone)
	return err
}

// listenAddress returns the listen address. Without TLS, the default is
// a loopback address, so that plain HTTP stays on the host.
func (conf config) listenAddress() string {
	switch {
	case conf.Listen != "":
		return conf.Listen
	case conf.TLS.CertFile != "":
		return defaultListen
	}
	return defaultProxyAddr
}

// plainOnNetwork reports if the server serves plain HTTP on an address
// that other hosts can reach.
func (conf config) plainOnNetwork() bool {
	if conf.TLS.CertFile != "" {
		return false
	}
	host, _, err := net.SplitHostPort(conf.listenAddress())
	if err != nil {
		return true
	}
	addr := net.ParseIP(host)
	return host != "localhost" && (addr == nil || !addr.IsLoopback())
}

// relayRetention converts the retention section for the relay service.
func (conf config) relayRetention() (relay.Retention, error) {
	ret := conf.Retention
	location, err := time.LoadLocation(ret.Timezone)
	if err != nil {
		return relay.Retention{}, err
	}
	return relay.Retention{
		Enabled: ret.Enabled, ProtectMergeBases: ret.ProtectMergeBases,
		Policy: retention.Policy{
			Recent: ret.Recent, Daily: ret.Daily, Weekly: ret.Weekly,
			Monthly: ret.Monthly, Yearly: ret.Yearly, Location: location,
		},
	}, nil
}

// adminToken reads the admin token from the environment or from a file,
// for example a Docker secret. No token turns device management off.
func adminToken(getenv func(string) string) (string, error) {
	token := getenv(envAdminToken)
	if path := getenv(envAdminFile); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		token = string(data)
	}
	token = strings.TrimSpace(token)
	if token != "" && len(token) < minAdminToken {
		return "", fmt.Errorf("the admin token needs %d or more characters", minAdminToken)
	}
	return token, nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Command keerelay-server stores and distributes encrypted KDBX
// revisions for one vault. It never decrypts them.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/403-html/keerelay/adapter/fsstore"
	"github.com/403-html/keerelay/adapter/httpapi"
	"github.com/403-html/keerelay/app/relay"
)

// Exit codes and timeouts of the server.
const (
	exitOK            = 0
	exitError         = 1
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 5 * time.Minute
	writeTimeout      = 5 * time.Minute
	idleTimeout       = 2 * time.Minute
	shutdownTimeout   = 15 * time.Second
	keepAlive         = 25 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	if len(args) > 0 && args[0] == "health" {
		return health(args[1:], http.DefaultTransport)
	}
	if len(args) > 0 && args[0] == "cert" {
		return runCert(args[1:], out, os.Getenv, time.Now())
	}
	if len(args) > 0 {
		if _, ok := controlCommands[args[0]]; ok {
			return control(args[0], args[1:], out, os.Getenv)
		}
	}
	flags := flag.NewFlagSet("keerelay-server", flag.ContinueOnError)
	path := flags.String("config", os.Getenv("KEERELAY_CONFIG"), "YAML configuration file")
	if err := flags.Parse(args); err != nil {
		return exitError
	}
	logger := slog.New(slog.NewJSONHandler(out, nil))
	if err := serve(*path, logger); err != nil {
		logger.Error("server stopped", slog.String("error", err.Error()))
		return exitError
	}
	return exitOK
}

func serve(path string, logger *slog.Logger) error {
	conf, err := loadConfig(path)
	if err != nil {
		return err
	}
	if conf.TLS.CertFile != "" && !exists(conf.TLS.CertFile) {
		return fmt.Errorf("there is no certificate at %s. Run \"keerelay-server cert -host <name>\", "+
			"or set tls.cert_file to your certificate", conf.TLS.CertFile)
	}
	parts, err := newParts(conf, logger)
	if err != nil {
		return err
	}
	defer func() { _ = parts.lock.Close() }()
	service, hub := parts.service, parts.hub
	if control, err := listenControl(conf.DataDir, owner{service, hub}, logger); err != nil {
		logger.Warn("keerelay-server code does not work", slog.String("error", err.Error()))
	} else {
		defer func() { _ = control.Close() }()
	}
	server := newServer(conf, newAPI(conf, parts, logger), logger)
	server.RegisterOnShutdown(hub.Close)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go cleanupLoop(ctx, service, conf.Retention.CleanupInterval, logger)
	if conf.plainOnNetwork() {
		logger.Warn("plain HTTP on a network address: tokens and data are not encrypted",
			slog.String("listen", conf.listenAddress()))
	}
	logger.Info("server started", slog.String("listen", conf.listenAddress()),
		slog.Bool("tls", conf.TLS.CertFile != ""), slog.Int("revisions", len(service.Revisions())))
	return listen(ctx, server, logger, func() error {
		if conf.TLS.CertFile != "" {
			return server.ListenAndServeTLS(conf.TLS.CertFile, conf.TLS.KeyFile)
		}
		return server.ListenAndServe()
	})
}

// listen runs start until ctx ends. Then it waits for open requests,
// because start returns at the beginning of the shutdown.
func listen(ctx context.Context, server *http.Server, logger *slog.Logger, start func() error) error {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		shutdownOnDone(ctx, server, logger)
	}()
	err := start()
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

// parts are the service and the adapters of a running server.
type parts struct {
	service *relay.Service
	hub     *httpapi.Hub
	// lock holds the data directory until the server stops.
	lock io.Closer
}

func newParts(conf config, logger *slog.Logger) (parts, error) {
	ret, err := conf.relayRetention()
	if err != nil {
		return parts{}, err
	}
	lock, err := fsstore.Lock(conf.DataDir)
	if err != nil {
		return parts{}, err
	}
	hub := httpapi.NewHub()
	service, err := relay.New(relay.Config{
		Retention: ret, MaxStorage: conf.MaxStorage, Logger: logger,
	}, fsstore.Revisions{Dir: conf.DataDir}, fsstore.Devices{Dir: conf.DataDir}, hub)
	if err != nil {
		_ = lock.Close()
		return parts{}, err
	}
	return parts{service: service, hub: hub, lock: lock}, nil
}

func newAPI(conf config, parts parts, logger *slog.Logger) *httpapi.API {
	return httpapi.New(httpapi.Config{
		Vault: parts.service, Hub: parts.hub, Logger: logger,
		MaxUpload: conf.MaxUpload, MaxTransfers: conf.MaxTransfers,
		KeepAlive: keepAlive, BehindProxy: conf.TLS.BehindProxy,
	})
}

func newServer(conf config, handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              conf.listenAddress(),
		Handler:           handler,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

func shutdownOnDone(ctx context.Context, server *http.Server, logger *slog.Logger) {
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		logger.Warn("shutdown", slog.String("error", err.Error()))
	}
}

// cleanupLoop runs the retention cleanup at start and after each interval.
func cleanupLoop(ctx context.Context, service *relay.Service, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		cleanup(service, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func cleanup(service *relay.Service, logger *slog.Logger) {
	deleted, err := service.Cleanup()
	if err != nil {
		logger.Error("cleanup failed", slog.String("error", err.Error()))
	}
	if len(deleted) > 0 {
		logger.Info("cleanup", slog.Int("deleted", len(deleted)), slog.Any("revisions", deleted))
	}
}

// health checks the health endpoint, for a Docker HEALTHCHECK. The image
// has no curl. Exit status 0 means healthy.
func health(args []string, transport http.RoundTripper) int {
	flags := flag.NewFlagSet("keerelay-server health", flag.ContinueOnError)
	target := flags.String("url", "http://127.0.0.1:8443/healthz", "health endpoint")
	insecure := flags.Bool("insecure", false, "skip the TLS check, for a loopback address only")
	if err := flags.Parse(args); err != nil {
		return exitError
	}
	if *insecure {
		if !loopback(*target) {
			fmt.Fprintln(os.Stderr, "health: -insecure needs a loopback address")
			return exitError
		}
		transport = &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, MinVersion: tls.VersionTLS12,
		}}
	}
	client := &http.Client{Transport: transport, Timeout: readHeaderTimeout}
	response, err := client.Get(*target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "health:", err)
		return exitError
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health: status", response.StatusCode)
		return exitError
	}
	return exitOK
}

func loopback(target string) bool {
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	if host == "localhost" {
		return true
	}
	addr := net.ParseIP(host)
	return addr != nil && addr.IsLoopback()
}

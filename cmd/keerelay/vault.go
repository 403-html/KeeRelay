// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

// errSettings ends an event stream of old settings.
var errSettings = errors.New("the settings changed")

// linkedVault implements the daemon.Vault port. It reads the settings for
// each call.
type linkedVault struct {
	program *program
	keys    *masterKeys
}

// Stamp implements daemon.Vault.
func (linked linkedVault) Stamp() (string, error) {
	config, err := linked.program.config()
	if err != nil {
		return "", err
	}
	return dbfile.Store{}.Stamp(config.Database), nil
}

// paths returns the database and the lock files next to it.
func (linked linkedVault) paths() []string {
	config, err := linked.program.config()
	if err != nil {
		return nil
	}
	return append(dbfile.LockFiles(config.Database), config.Database)
}

// InSync implements daemon.Vault.
func (linked linkedVault) InSync(number uint64) bool {
	config, err := linked.program.config()
	return err == nil && linked.program.offline(context.Background(), config).InSync(number)
}

// Sync implements daemon.Vault. It takes the lock first, because another
// command can change the settings and the state.
func (linked linkedVault) Sync(ctx context.Context) (client.Result, error) {
	unlock, err := linked.program.takeLock()
	if err != nil {
		return client.Result{}, err
	}
	defer unlock()
	config, err := linked.program.config()
	if err != nil {
		return client.Result{}, err
	}
	service, err := linked.program.service(ctx, config)
	if err != nil {
		return client.Result{}, err
	}
	service.Databases = &kdbxfile.Unlocker{Ask: linked.keys.ask(config), Ready: linked.keys.ready}
	return service.Sync(ctx, client.Options{Background: true})
}

// Watch implements daemon.Vault. It ends the stream if the settings or
// the registration change.
func (linked linkedVault) Watch(ctx context.Context, notify func(uint64)) error {
	first, err := linked.connection()
	if err != nil {
		return err
	}
	remote, err := linked.program.connect(first.config, first.token)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		for linked.program.pause(ctx, linked.program.daemonTimes.recheck) == nil {
			if now, err := linked.connection(); err != nil || now != first {
				cancel(errSettings)
			}
		}
	}()
	return remote.Watch(ctx, notify)
}

// connection has all settings of an event stream.
type connection struct {
	config replica.Config
	token  string
	// caSum is the digest of the private CA.
	caSum string
}

func (linked linkedVault) connection() (connection, error) {
	config, err := linked.program.config()
	if err != nil {
		return connection{}, err
	}
	token, err := linked.program.account().Token(config.Server)
	if err != nil {
		return connection{}, err
	}
	caPEM, err := readCA(config)
	return connection{config: config, token: token, caSum: vault.Sum(caPEM)}, err
}

// Unlock implements daemon.Vault.
func (linked linkedVault) Unlock(ctx context.Context, password string) error {
	locks := linked.keys.count()
	config, err := linked.program.config()
	if err != nil {
		return err
	}
	data, err := dbfile.Store{}.Read(config.Database)
	if err != nil {
		return err
	}
	if err := kdbxfile.Check(data); err != nil {
		return err
	}
	keys := masterKeys{password: &password}
	if _, err := (&kdbxfile.Unlocker{Ask: keys.ask(config)}).Open("local database", data); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return linked.keys.set(password, locks)
}

// Lock implements daemon.Vault.
func (linked linkedVault) Lock() { linked.keys.forget() }

// errLockedAgain means that a lock command came during an unlock.
var errLockedAgain = errors.New("another command locked the daemon")

// masterKeys has the master password in memory only.
type masterKeys struct {
	lock     sync.Mutex
	password *string
	// locks counts the lock commands.
	locks int
}

func (keys *masterKeys) count() int {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	return keys.locks
}

// set keeps the password, unless there was a lock command after count.
func (keys *masterKeys) set(password string, locks int) error {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	if keys.locks != locks {
		return errLockedAgain
	}
	keys.password = &password
	return nil
}

func (keys *masterKeys) forget() {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	keys.password = nil
	keys.locks++
}

func (keys *masterKeys) ready() bool {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	return keys.password != nil
}

func (keys *masterKeys) ask(config replica.Config) kdbxfile.Ask {
	return func(label string, attempt int) ([]*gkp.DBCredentials, error) {
		keys.lock.Lock()
		password := keys.password
		keys.lock.Unlock()
		if password == nil {
			return nil, replica.ErrLocked
		}
		if attempt > 0 {
			return nil, fmt.Errorf("%w for the %s. If the key changed, run sync", replica.ErrCredentials, label)
		}
		return credentials(*password, []string{config.KeyFile, config.OldKeyFile})
	}
}

// cachedTokens keeps the last token in memory. The credential store can
// show a question to the user each time, so the daemon reads it once.
type cachedTokens struct {
	client.Tokens
	lock   sync.Mutex
	device replica.Device
	token  string
}

// Get implements client.Tokens.
func (tokens *cachedTokens) Get(device replica.Device) (string, error) {
	tokens.lock.Lock()
	defer tokens.lock.Unlock()
	if tokens.token != "" && tokens.device == device {
		return tokens.token, nil
	}
	token, err := tokens.Tokens.Get(device)
	if err == nil {
		tokens.device, tokens.token = device, token
	}
	return token, err
}

// sharedTransport keeps the connections between syncs. A new transport for
// each sync would leave many open connections.
type sharedTransport struct {
	make func(caPEM []byte) (http.RoundTripper, error)
	lock sync.Mutex
	// current is for the certificates in caPEM.
	caPEM   string
	current http.RoundTripper
}

func (shared *sharedTransport) get(caPEM []byte) (http.RoundTripper, error) {
	shared.lock.Lock()
	defer shared.lock.Unlock()
	if shared.current != nil && shared.caPEM == string(caPEM) {
		return shared.current, nil
	}
	transport, err := shared.make(caPEM)
	if err != nil {
		return nil, err
	}
	if old, ok := shared.current.(interface{ CloseIdleConnections() }); ok {
		old.CloseIdleConnections()
	}
	shared.caPEM, shared.current = string(caPEM), transport
	return transport, nil
}

// daemonLog implements daemon.Log. It never gets database content.
type daemonLog struct{ logger *slog.Logger }

// newLog returns a log. The journal of systemd has its own times.
// newLog returns the log of a daemon. The lines of a copy have its name.
func newLog(out io.Writer, noTime bool, copyName string) daemonLog {
	opts := &slog.HandlerOptions{ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
		if noTime && len(groups) == 0 && attr.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return attr
	}}
	logger := slog.New(slog.NewTextHandler(out, opts))
	if copyName != "" {
		logger = logger.With(slog.String("copy", copyName))
	}
	return daemonLog{logger}
}

// Started records the start of the daemon.
func (log daemonLog) Started(report status.Report) { log.report("started", report) }

// Changed implements daemon.Log.
func (log daemonLog) Changed(report status.Report) { log.report("status", report) }

// report leaves out the values that tell nothing.
func (log daemonLog) report(text string, report status.Report) {
	attrs := []any{slog.String("state", string(report.State)), slog.Uint64("revision", report.Revision)}
	if report.Conflicts > 0 {
		attrs = append(attrs, slog.Int("conflicts", report.Conflicts))
	}
	if report.Message != "" {
		attrs = append(attrs, slog.String("message", report.Message))
	}
	log.logger.Info(text, attrs...)
}

// Completed implements daemon.Log.
func (log daemonLog) Completed(result client.Result) {
	attrs := []any{slog.Any("operations", result.Operations), slog.Uint64("revision", result.Base.Revision)}
	if result.Dropped {
		attrs = append(attrs, slog.Bool("dropped_choices", true))
	}
	log.logger.Info("sync", attrs...)
}

// Failed implements daemon.Log.
func (log daemonLog) Failed(task string, err error) {
	log.logger.Warn("failed", slog.String("task", task), slog.String("error", err.Error()))
}

// Times of the daemon.
const (
	tickTime    = 5 * time.Second
	settleTime  = 2 * time.Second
	recheckTime = 30 * time.Second
)

// times are the times of the daemon. The tests use shorter times.
type times struct{ tick, settle, recheck time.Duration }

var defaultTimes = times{tick: tickTime, settle: settleTime, recheck: recheckTime}

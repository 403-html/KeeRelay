// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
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
func (linked linkedVault) Stamp() string {
	config, err := linked.program.config()
	if err != nil {
		return ""
	}
	return dbfile.Store{}.Stamp(config.Database)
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

// Sync implements daemon.Vault.
func (linked linkedVault) Sync(ctx context.Context) (client.Result, error) {
	config, err := linked.program.config()
	if err != nil {
		return client.Result{}, err
	}
	service, err := linked.program.service(ctx, config)
	if err != nil {
		return client.Result{}, err
	}
	service.Databases = &kdbxfile.Unlocker{Ask: linked.keys.ask(config)}
	unlock, err := linked.program.takeLock()
	if err != nil {
		return client.Result{}, err
	}
	defer unlock()
	return service.Sync(ctx, client.Options{Background: true})
}

// Watch implements daemon.Vault. It ends the stream if the settings or
// the registration change.
func (linked linkedVault) Watch(ctx context.Context, notify func(uint64)) error {
	config, err := linked.program.config()
	if err != nil {
		return err
	}
	token, err := linked.program.account().Token(config.Server)
	if err != nil {
		return err
	}
	remote, err := linked.program.connect(config, token)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		for linked.program.pause(ctx, linked.program.daemonTimes.recheck) == nil {
			now, err := linked.program.config()
			current, tokenErr := linked.program.account().Token(now.Server)
			if err != nil || tokenErr != nil || now != config || current != token {
				cancel(errSettings)
			}
		}
	}()
	return remote.Watch(ctx, notify)
}

// Unlock implements daemon.Vault.
func (linked linkedVault) Unlock(_ context.Context, password string) error {
	config, err := linked.program.config()
	if err != nil {
		return err
	}
	data, err := dbfile.Store{}.Read(config.Database)
	if err != nil {
		return err
	}
	var keys masterKeys
	keys.set(password)
	if err := kdbxfile.Check(data); err != nil {
		return err
	}
	if _, err := (&kdbxfile.Unlocker{Ask: keys.ask(config)}).Open("local database", data); err != nil {
		return err
	}
	linked.keys.set(password)
	return nil
}

// Lock implements daemon.Vault.
func (linked linkedVault) Lock() { linked.keys.forget() }

// masterKeys has the master password in memory only.
type masterKeys struct {
	lock     sync.Mutex
	password *string
}

func (keys *masterKeys) set(password string) {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	keys.password = &password
}

func (keys *masterKeys) forget() {
	keys.lock.Lock()
	defer keys.lock.Unlock()
	keys.password = nil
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

// daemonLog implements daemon.Log. It never gets database content.
type daemonLog struct{ logger *slog.Logger }

// newLog returns a log. The journal of systemd has its own times.
func newLog(out io.Writer, noTime bool) daemonLog {
	opts := &slog.HandlerOptions{ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
		if noTime && len(groups) == 0 && attr.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return attr
	}}
	return daemonLog{slog.New(slog.NewTextHandler(out, opts))}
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

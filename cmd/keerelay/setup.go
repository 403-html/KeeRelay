// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/httpclient"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
)

// init sets up what is missing: the settings, the registration of the
// device and the link. It is safe to run it again.
func (program *program) init(ctx context.Context, flags *flag.FlagSet, args []string) error {
	name, err := program.initConfig(flags, args)
	if err != nil {
		return err
	}
	config, err := program.config()
	if err != nil {
		return err
	}
	if err := program.enroll(ctx, config, name); err != nil {
		return err
	}
	service, err := program.service(ctx, config)
	if err != nil {
		return err
	}
	result, err := service.Setup(ctx, client.Options{})
	if err != nil {
		return err
	}
	program.printf("Database: %s\n", config.Database)
	return program.showSync(result, false)
}

// initConfig writes the flags and the path to the config file. Without
// them, the file stays as the user wrote it.
func (program *program) initConfig(flags *flag.FlagSet, args []string) (string, error) {
	config, err := program.store.LoadConfig()
	if err != nil {
		return "", err
	}
	old := config
	host, _ := os.Hostname()
	name := flags.String("name", host, "name of this device on the server")
	flags.StringVar(&config.Server, "server", config.Server, "server address, for example https://keerelay.example:8443")
	caFile := flags.String("ca-file", "", "PEM file with the CA of a private server certificate")
	keyFile := flags.String("key-file", "", "key file of the database")
	rest, err := parse(flags, args, -1)
	if err != nil {
		return "", err
	}
	if len(rest) > 1 {
		return "", errors.New("give one database")
	}
	// A relative path on the command line starts at the current directory.
	for _, item := range []struct {
		path   string
		target *string
	}{{strings.Join(rest, ""), &config.Database}, {*caFile, &config.CAFile}, {*keyFile, &config.KeyFile}} {
		if item.path == "" {
			continue
		}
		if *item.target, err = filepath.Abs(item.path); err != nil {
			return "", err
		}
	}
	if config == old {
		return *name, nil
	}
	return *name, program.store.SaveConfig(config)
}

// config returns the checked settings with absolute paths.
func (program *program) config() (replica.Config, error) {
	config, err := program.store.LoadConfig()
	if err != nil {
		return config, err
	}
	return program.checked(config)
}

// checked returns settings with a checked address and absolute paths.
func (program *program) checked(config replica.Config) (replica.Config, error) {
	if config.Server == "" || config.Database == "" {
		return config, fmt.Errorf("%s needs server and database. Run \"keerelay init -server <address> <file>\"",
			program.store.ConfigPath())
	}
	var err error
	if config.Server, err = httpclient.Address(config.Server); err != nil {
		return config, err
	}
	for _, path := range []*string{&config.Database, &config.KeyFile, &config.OldKeyFile, &config.CAFile} {
		if *path, err = program.expand(*path); err != nil {
			return config, err
		}
	}
	return config, nil
}

// expand replaces a leading "~" with the home directory. A relative path
// in the config file starts at the directory of that file.
func (program *program) expand(path string) (string, error) {
	if path == "" || filepath.IsAbs(path) {
		return path, nil
	}
	if rest, ok := strings.CutPrefix(filepath.ToSlash(path), "~/"); ok {
		home, err := os.UserHomeDir()
		return filepath.Join(home, rest), err
	}
	return filepath.Join(program.store.Dir, path), nil
}

// enroll asks for a token only if the server does not accept the stored
// token.
func (program *program) enroll(ctx context.Context, config replica.Config, name string) error {
	server, err := program.connect(config, "")
	if err != nil {
		return err
	}
	account := program.account()
	account.Server = server
	ready, err := account.Ready(ctx, config.Server)
	if err != nil || ready {
		return err
	}
	token, err := program.token(ctx, config.Server)
	if err != nil {
		return err
	}
	enrolled, err := account.Enroll(ctx, config.Server, name, token)
	if err != nil {
		return err
	}
	if enrolled.CleanupError != nil {
		program.warnf("warning: the old token is still in the credential store: %v", enrolled.CleanupError)
	}
	program.printf("This device is %q on %s.\n", enrolled.Device.Name, enrolled.Device.Server)
	return nil
}

// token returns the token for a new registration. The variable counts
// for the first server only, because a changed config could name a
// server that must not get it.
func (program *program) token(ctx context.Context, server string) (string, error) {
	device, err := program.store.LoadDevice()
	if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
		return "", err
	}
	token, text := program.getenv(envAdminToken), "Admin token or device token for "+server
	if token != "" && err == nil && device.Server != server {
		token, text = "", "The server address changed, so "+envAdminToken+" is not used. "+text
	}
	if token == "" {
		if token, err = program.secret(ctx, text); err != nil {
			return "", err
		}
	}
	if token = strings.TrimSpace(token); token == "" {
		return "", errors.New("the token is empty")
	}
	return token, nil
}

func (program *program) account() client.Account {
	return client.Account{Tokens: program.tokens, Devices: program.store}
}

func (program *program) connect(config replica.Config, token string) (*httpclient.Client, error) {
	caPEM, err := readCA(config)
	if err != nil {
		return nil, err
	}
	transport, err := program.transport(caPEM)
	if err != nil {
		return nil, err
	}
	return httpclient.New(config.Server, token, transport)
}

// readCA returns the private CA, or nothing without one.
func readCA(config replica.Config) ([]byte, error) {
	if config.CAFile == "" {
		return nil, nil
	}
	return os.ReadFile(config.CAFile)
}

// service returns the sync use cases for the server in the config.
func (program *program) service(ctx context.Context, config replica.Config) (client.Service, error) {
	token, err := program.account().Token(config.Server)
	if err != nil {
		return client.Service{}, err
	}
	remote, err := program.connect(config, token)
	if err != nil {
		return client.Service{}, err
	}
	device, err := program.store.LoadDevice()
	if err != nil {
		return client.Service{}, err
	}
	service := program.offline(ctx, config)
	service.Remote, service.DeviceID = remote, device.DeviceID
	return service, nil
}

// offline returns the use cases that do not need the server.
func (program *program) offline(ctx context.Context, config replica.Config) client.Service {
	return client.Service{
		Database:  config.Database,
		Server:    config.Server,
		Files:     dbfile.Store{Backups: filepath.Join(program.store.Dir, "backups")},
		States:    program.store,
		Databases: &kdbxfile.Unlocker{Ask: program.ask(ctx, config.KeyFile, config.OldKeyFile)},
		Pause:     program.pause,
		Now:       time.Now,
	}
}

func (program *program) reset(_ context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	if err := program.store.Delete(); err != nil {
		return err
	}
	device, err := program.account().Forget()
	if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
		return err
	}
	program.printf("This device is disconnected. The database, the backups and config.yaml stay.\n")
	if err == nil {
		program.printf("Ask the admin to revoke device %q (%s).\n", device.Name, device.DeviceID)
	}
	return nil
}

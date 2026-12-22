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
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/vault"
)

// init sets up what is missing: the settings, the registration of the
// device and the link. It is safe to run it again.
func (program *program) init(ctx context.Context, flags *flag.FlagSet, args []string) error {
	name, typed, err := program.initConfig(ctx, flags, args)
	if err != nil {
		return err
	}
	config, err := program.config()
	if err != nil {
		return err
	}
	if err := program.enroll(ctx, config, name, typed.Code); err != nil {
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
// them, the file stays as the user wrote it. The server can be a setup
// string, with the code and the hash of the certificate.
func (program *program) initConfig(ctx context.Context, flags *flag.FlagSet, args []string) (string, setup.String, error) {
	config, err := program.store.LoadConfig()
	if err != nil {
		return "", setup.String{}, err
	}
	old := config
	name := flags.String("name", program.deviceName(), "name of this device on the server")
	flags.StringVar(&config.Server, "server", config.Server,
		"server address, for example https://keerelay.example:8443, or the setup string of \"keerelay-server code\"")
	caFile := flags.String("ca-file", "", "PEM file with the CA of a private server certificate")
	keyFile := flags.String("key-file", "", "key file of the database")
	rest, err := parse(flags, args, -1)
	if err != nil {
		return "", setup.String{}, err
	}
	if len(rest) > 1 {
		return "", setup.String{}, errors.New("give one database")
	}
	typed, err := program.readSetup(ctx, &config)
	if err != nil {
		return "", typed, err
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
			return "", typed, err
		}
	}
	if config == old {
		return *name, typed, nil
	}
	return *name, typed, program.store.SaveConfig(config)
}

// deviceName is the name of the computer. A copy adds its name, for
// example "laptop-usb".
func (program *program) deviceName() string {
	host, _ := os.Hostname()
	if program.copyName == "" {
		return host
	}
	return strings.TrimPrefix(host+"-"+program.copyName, "-")
}

// config returns the checked settings with absolute paths.
func (program *program) config() (replica.Config, error) {
	config, err := program.store.LoadConfig()
	if err != nil {
		return config, err
	}
	return program.checked(config)
}

// notConfigured is a replica.ErrNotConfigured with the path of the
// settings, so that the tray client can offer the setup.
type notConfigured struct{ path string }

func (err notConfigured) Error() string {
	return err.path + ` needs server and database. Run "keerelay init -server <address> <file>"`
}

func (notConfigured) Unwrap() error { return replica.ErrNotConfigured }

// checked returns settings with a checked address and absolute paths.
func (program *program) checked(config replica.Config) (replica.Config, error) {
	if config.Database == "" {
		return config, notConfigured{path: program.store.ConfigPath()}
	}
	config, err := program.reachable(config)
	if err != nil {
		return config, err
	}
	return config, program.checkShared(config.Database)
}

// reachable returns settings that are complete for the server. The
// database can be empty, because the user selects it later.
func (program *program) reachable(config replica.Config) (replica.Config, error) {
	if config.Server == "" {
		return config, notConfigured{path: program.store.ConfigPath()}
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

// enroll asks for a code only if the server does not accept the stored
// token.
func (program *program) enroll(ctx context.Context, config replica.Config, name, code string) error {
	server, err := program.connect(config, "")
	if err != nil {
		return err
	}
	account := program.account()
	account.Server = server
	ready, err := account.Ready(ctx, config.Server)
	if errors.Is(err, replica.ErrCertificate) {
		return program.certificateHint(ctx, config.Server, err)
	}
	if err != nil || ready {
		return err
	}
	if code == "" {
		code, err = program.code(ctx, config.Server)
	}
	if err != nil {
		return err
	}
	enrolled, err := account.Enroll(ctx, config.Server, name, code)
	if errors.Is(err, vault.ErrUnauthorized) {
		return fmt.Errorf("the server does not accept this code. A code works one time, for 20 minutes: %w", err)
	}
	if err != nil {
		return err
	}
	if enrolled.CleanupError != nil {
		program.warnf("warning: the old token is still in the credential store: %v", enrolled.CleanupError)
	}
	program.printf("This device is %q on %s.\n", enrolled.Device.Name, enrolled.Device.Server)
	return nil
}

// code asks for a code from "keerelay-server code".
func (program *program) code(ctx context.Context, server string) (string, error) {
	code, err := program.secret(ctx, "Code for "+server+" (run \"keerelay-server code\" on the server)")
	if err != nil {
		return "", err
	}
	if code = strings.TrimSpace(code); code == "" {
		return "", errors.New("the code is empty")
	}
	return code, nil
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

// readSetup reads a setup string in the server address. It checks the
// certificate with the hash before the device sends the code.
func (program *program) readSetup(ctx context.Context, config *replica.Config) (setup.String, error) {
	typed, ok := setup.Parse(config.Server)
	if !ok {
		return typed, nil
	}
	config.Server = typed.Server
	if typed.Hash == "" {
		return typed, nil
	}
	return typed, program.pinned(ctx, config, typed.Hash)
}

// pinned checks the certificate of the server with the hash of a setup
// string, before the device sends the code. If the system does not trust
// the certificate, the device keeps it as its CA file.
func (program *program) pinned(ctx context.Context, config *replica.Config, hash string) error {
	peeked, err := program.peek(ctx, config.Server)
	if err != nil {
		return err
	}
	if !setup.Same(hash, setup.Hash(peeked.Certificate)) {
		return setup.ErrMismatch
	}
	if peeked.Trusted {
		return nil
	}
	config.CAFile, err = program.store.SaveCertificate(peeked.Certificate)
	return err
}

// untrusted adds the hash of the certificate to a certificate error, so
// that the user can compare it.
func (program *program) untrusted(ctx context.Context, server string, err error) error {
	peeked, peekErr := program.peek(ctx, server)
	if peekErr != nil || peeked.Trusted {
		return err
	}
	return setup.Untrusted{Hash: setup.Hash(peeked.Certificate)}
}

// certificateHint tells the user how to trust the certificate.
func (program *program) certificateHint(ctx context.Context, server string, err error) error {
	var untrusted setup.Untrusted
	if !errors.As(program.untrusted(ctx, server, err), &untrusted) {
		return err
	}
	return fmt.Errorf("the system does not trust the certificate of the server. Its hash is %s. "+
		"Compare it with \"keerelay-server code\", and then use the setup string or -ca-file: %w", untrusted.Hash, err)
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

func (program *program) reset(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	device, leaveErr, err := program.unregister(ctx)
	if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
		return err
	}
	program.printf("This device is disconnected. The database, the backups and config.yaml stay.\n")
	switch {
	case err != nil:
	case leaveErr == nil:
		program.printf("The server revoked device %q (%s).\n", device.Name, device.DeviceID)
	default:
		program.warnf("the server did not revoke the device: %v", leaveErr)
		program.printf("On the server, run \"keerelay-server revoke %s\" for device %q.\n", device.DeviceID, device.Name)
	}
	return nil
}

// unregister revokes the device on the server and forgets it here. A
// failed revoke is leaveErr, because the device is still forgotten.
func (program *program) unregister(ctx context.Context) (replica.Device, error, error) {
	leaveErr := program.leave(ctx)
	if err := program.store.Delete(); err != nil {
		return replica.Device{}, leaveErr, err
	}
	device, err := program.account().Forget()
	return device, leaveErr, err
}

// leave revokes this device on the server. A reset also works offline,
// so the caller only reports an error.
func (program *program) leave(ctx context.Context) error {
	config, err := program.config()
	if err != nil {
		return err
	}
	token, err := program.account().Token(config.Server)
	if err != nil {
		return err
	}
	server, err := program.connect(config, token)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, leaveTimeout)
	defer cancel()
	return server.Leave(ctx, token)
}

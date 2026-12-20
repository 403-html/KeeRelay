// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Command keerelay syncs a local KeePass database with a KeeRelay server.
//
// Exit status: 0 for success, 1 for an error, 2 for unresolved conflicts.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/httpclient"
	"github.com/403-html/keerelay/adapter/tokenstore"
	"github.com/403-html/keerelay/app/client"
)

// Exit codes of keerelay.
const (
	exitOK        = 0
	exitError     = 1
	exitConflicts = 2
)

// Environment variables of keerelay.
const (
	envDir        = "KEERELAY_CONFIG_DIR"
	envPassword   = "KEERELAY_PASSWORD"
	envAdminToken = "KEERELAY_ADMIN_TOKEN"
)

const usage = `Usage: keerelay <command> [flags] [arguments]

  init [file]           Set up this device and do the first sync
  sync                  Upload, download or merge the changes
  status                Show the settings and the conflicts, without the server
  conflicts             Show both versions of each conflict
  resolve <id>=<side>   Select the local or the remote version
  reset                 Disconnect this device, but keep the database

The settings are in config.yaml. "keerelay status" shows its path.
Run "keerelay <command> -h" for the flags of a command.
`

// errConflicts ends a command with exitConflicts.
var errConflicts = errors.New("conflicts need a choice")

// program has the connections of the commands to the outside world.
type program struct {
	out, errs io.Writer
	getenv    func(string) string
	// secret asks for a secret without an echo.
	secret    func(ctx context.Context, prompt string) (string, error)
	transport func(caPEM []byte) (http.RoundTripper, error)
	tokens    client.Tokens
	pause     client.Pause
	store     devicestore.Store
}

// command runs one command with its flags and arguments.
type command func(program *program, ctx context.Context, flags *flag.FlagSet, args []string) error

var commands = map[string]command{
	"init": (*program).init, "sync": (*program).sync, "status": (*program).status,
	"conflicts": (*program).conflicts, "resolve": (*program).resolve, "reset": (*program).reset,
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A merge cannot stop in the middle of the key derivation. So the
	// second signal ends the process.
	context.AfterFunc(ctx, stop)
	program := &program{
		out: os.Stdout, errs: os.Stderr, getenv: os.Getenv,
		secret: newPrompt(os.Stdin, os.Stderr).secret, transport: transport,
		tokens: tokenstore.Store{}, pause: pause,
	}
	code := program.run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func transport(caPEM []byte) (http.RoundTripper, error) {
	return httpclient.NewTransport(caPEM)
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (program *program) run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(program.errs, usage)
		return exitError
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(program.out, usage)
		return exitOK
	}
	selected, ok := commands[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(program.errs, "keerelay: unknown command %q. Run \"keerelay help\".\n", args[0])
		return exitError
	}
	return program.code(program.start(ctx, selected, args))
}

func (program *program) code(err error) int {
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.Is(err, errConflicts):
		return exitConflicts
	}
	program.warnf("%v", err)
	return exitError
}

// start locks the configuration directory and runs the command. Two
// commands at the same time could overwrite the state of each other.
func (program *program) start(ctx context.Context, selected command, args []string) error {
	dir, err := program.configDir()
	if err != nil {
		return err
	}
	lock, err := filelock.Lock(dir)
	if errors.Is(err, filelock.ErrLocked) {
		return errors.New("another keerelay command is running")
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	program.store = devicestore.Store{Dir: dir}
	if err := program.store.CheckDir(); err != nil {
		return err
	}
	flags := flag.NewFlagSet("keerelay "+args[0], flag.ContinueOnError)
	flags.SetOutput(program.errs)
	return selected(program, ctx, flags, args[1:])
}

func (program *program) configDir() (string, error) {
	if dir := program.getenv(envDir); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keerelay"), nil
}

// parse reads flags and arguments in any order. It returns an error if
// the number of arguments is not count. A negative count allows all.
func parse(flags *flag.FlagSet, args []string, count int) ([]string, error) {
	var rest []string
	for range len(args) + 1 {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			break
		}
		rest = append(rest, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if count >= 0 && len(rest) != count {
		return nil, fmt.Errorf("want %d arguments, got %d", count, len(rest))
	}
	return rest, nil
}

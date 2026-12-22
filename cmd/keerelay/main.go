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
	"syscall"
	"time"

	"github.com/403-html/keerelay/adapter/autostart"
	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/httpclient"
	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/adapter/tokenstore"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
)

// Exit codes of keerelay.
const (
	exitOK        = 0
	exitError     = 1
	exitConflicts = 2
)

// A command waits 30 seconds for a sync of the daemon.
const (
	leaveTimeout = 10 * time.Second
	lockTries    = 120
	lockDelay    = 250 * time.Millisecond
)

// Environment variables of keerelay.
const (
	envDir      = devicestore.EnvDir
	envPassword = "KEERELAY_PASSWORD"
)

const usage = `Usage: keerelay [-copy <name>] <command> [flags] [arguments]

  init [file]           Set up this device and do the first sync
  sync                  Upload, download or merge the changes
  status                Show the settings and the conflicts, without the server
  conflicts             Show both versions of each conflict
  resolve <id>=<side>   Select the local or the remote version
  reset                 Disconnect this device, but keep the database

  daemon                Run the automatic sync in the foreground
  daemon install        Start the daemon now and at each login
  daemon uninstall      Stop the daemon and do not start it at login
  daemon stop           Stop the running daemon
  pause, resume         Stop or start the automatic sync
  unlock, lock          Give the daemon the master password, or remove it
  tray [-daemon]        Show the status and a menu in the system tray
  install               Copy the programs to ~/.local/bin and add the
                        application menu entry, only on Linux
  update                Install the newest release, only on Linux. See -h for
                        the channels latest and edge
  version               Show the version

The settings are in config.yaml. "keerelay status" shows its path.
-copy selects another copy of the vault on this computer, for example a USB
drive. "keerelay -copy usb init /media/usb/vault.kdbx" adds one.
Run "keerelay <command> -h" for the flags of a command.
`

// errConflicts ends a command with exitConflicts.
var errConflicts = errors.New("conflicts need a choice")

// program has the connections of the commands to the outside world.
type program struct {
	out, errs io.Writer
	getenv    func(string) string
	// secret asks for a secret without an echo.
	secret    asker
	transport func(caPEM []byte) (http.RoundTripper, error)
	// peek returns the certificate of a server, for a setup string.
	peek func(ctx context.Context, server string) (httpclient.Peeked, error)
	// web is the connection to GitHub for an update. nil is the default.
	web    http.RoundTripper
	tokens client.Tokens
	pause  client.Pause
	// store is the directory of the selected copy. home is the directory
	// of the main copy, and copyName is empty for it.
	store, home devicestore.Store
	copyName    string
	// newCopy is true if the command makes the copy.
	newCopy bool
	// lockTries is how often a command waits for another command.
	lockTries int
	// daemonTimes are the times of the daemon.
	daemonTimes times
	// manage runs a program of the service manager.
	manage func(ctx context.Context, name string, args ...string) error
	// fromDesktop reports if a file manager started the program, not a
	// terminal. It can be nil.
	fromDesktop func() bool
}

// defaults starts the tray and the daemon if a file manager opened
// keerelay without a command. A terminal gets the usage.
func (program *program) defaults(args []string) []string {
	if len(args) == 0 && program.copyName == "" && program.fromDesktop != nil && program.fromDesktop() {
		return []string{trayCommand, "-daemon"}
	}
	return args
}

// action runs one command with its flags and arguments.
type action func(program *program, ctx context.Context, flags *flag.FlagSet, args []string) error

type command struct {
	run action
	// shared commands run at the same time as other commands. They do
	// not change the sync state.
	shared bool
}

var commands = map[string]command{
	"init": {run: (*program).init}, "sync": {run: (*program).sync},
	"conflicts": {run: (*program).conflicts}, "resolve": {run: (*program).resolve},
	"reset":  {run: (*program).reset},
	"status": {run: (*program).status, shared: true}, "daemon": {run: (*program).daemon, shared: true},
	"pause": {run: (*program).pauseSync, shared: true}, "resume": {run: (*program).resumeSync, shared: true},
	"unlock": {run: (*program).unlock, shared: true}, "lock": {run: (*program).lock, shared: true},
	trayCommand: {run: (*program).tray, shared: true}, "install": {run: (*program).installPrograms, shared: true},
	"update":  {run: (*program).update, shared: true},
	"version": {run: (*program).version, shared: true}, "--version": {run: (*program).version, shared: true},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A merge cannot stop in the middle of the key derivation. So the
	// second signal ends the process.
	context.AfterFunc(ctx, stop)
	program := &program{
		out: os.Stdout, errs: os.Stderr, getenv: os.Getenv,
		secret: newPrompt(os.Stdin, os.Stderr).secret, transport: transport, peek: httpclient.Peek,
		tokens: tokenstore.Store{}, pause: pause, lockTries: lockTries,
		daemonTimes: defaultTimes, manage: autostart.Execute, fromDesktop: fromDesktop,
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
	name, args, err := splitCopy(args)
	if err != nil {
		return program.exitCode(err)
	}
	program.copyName = name
	args = program.defaults(args)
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
	return program.exitCode(program.start(ctx, selected, args))
}

func (program *program) exitCode(err error) int {
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.Is(err, errConflicts):
		return exitConflicts
	}
	program.warnf("%v", err)
	return exitError
}

// start runs the command. Two commands that change the state cannot run
// at the same time, so these need the lock of the directory.
func (program *program) start(ctx context.Context, selected command, args []string) error {
	dir, err := devicestore.Find(program.getenv)
	if err != nil {
		return err
	}
	program.home = devicestore.Store{Dir: dir}
	if err := program.useCopy(args[0]); err != nil {
		return err
	}
	if selected.shared {
		if err := program.store.MakeDir(); err != nil {
			return err
		}
		return selected.run(program, ctx, program.flags(args[0]), args[1:])
	}
	err = askUnlocked(ctx, program.secret, func(secret asker) error {
		attempt := *program
		attempt.secret = secret
		return attempt.locked(ctx, selected, args)
	})
	if err == nil && args[0] == "reset" && program.copyName != "" {
		return program.removeCopy(ctx)
	}
	if err != nil && program.newCopy {
		// A failed init leaves no copy without a registration.
		_ = program.home.RemoveCopy(program.copyName)
	}
	// The daemon looks at the new state. They are possibly not running.
	_ = program.tellHome(ctx, ipc.Request{})
	_, _ = program.call(ctx, ipc.Request{Command: ipc.Sync})
	return err
}

// locked runs a command that changes the state.
func (program *program) locked(ctx context.Context, selected command, args []string) error {
	unlock, err := program.waitLock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return selected.run(program, ctx, program.flags(args[0]), args[1:])
}

func (program *program) flags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet("keerelay "+name, flag.ContinueOnError)
	flags.SetOutput(program.errs)
	return flags
}

// waitLock takes the lock of the directory. It waits if necessary.
func (program *program) waitLock(ctx context.Context) (func(), error) {
	unlock, err := program.takeLock()
	for range program.lockTries {
		if !errors.Is(err, replica.ErrSyncing) {
			break
		}
		if err := program.pause(ctx, lockDelay); err != nil {
			return nil, err
		}
		unlock, err = program.takeLock()
	}
	return unlock, err
}

// takeLock returns replica.ErrSyncing if another process has the lock.
func (program *program) takeLock() (func(), error) {
	lock, err := filelock.Lock(program.store.Dir)
	if errors.Is(err, filelock.ErrLocked) {
		return nil, replica.ErrSyncing
	}
	if err != nil {
		return nil, err
	}
	unlock := func() { _ = lock.Close() }
	if err := program.store.CheckDir(); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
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

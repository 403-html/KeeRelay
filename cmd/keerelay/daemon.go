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
	"sync"
	"time"

	"github.com/403-html/keerelay/adapter/autostart"
	"github.com/403-html/keerelay/adapter/coredump"
	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/filewatch"
	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/app/daemon"
	"github.com/403-html/keerelay/core/status"
)

func (program *program) daemon(ctx context.Context, flags *flag.FlagSet, args []string) error {
	noTime := flags.Bool("no-time", false, "leave out the time in the log, for example for journald")
	rest, err := parse(flags, args, -1)
	if err != nil {
		return err
	}
	switch strings.Join(rest, " ") {
	case "":
		return program.runDaemon(ctx, *noTime)
	case "install", "uninstall":
		if program.copyName != "" {
			return errors.New("the main daemon runs all copies, so install it without -copy")
		}
		if rest[0] == "install" {
			return program.install(ctx)
		}
		return program.uninstall(ctx)
	case "stop":
		return program.tell(ctx, ipc.Request{Command: ipc.Stop}, "The daemon stops.")
	}
	return fmt.Errorf("unknown daemon command %q", strings.Join(rest, " "))
}

// runDaemon runs the daemon until a signal or a stop command. The main
// daemon also runs a daemon for each other copy.
func (program *program) runDaemon(ctx context.Context, noTime bool) error {
	// A core dump could have the master password.
	if err := coredump.Disable(); err != nil {
		return err
	}
	program.tokens = &cachedTokens{Tokens: program.tokens}
	program.transport = (&sharedTransport{make: program.transport}).get
	var copies *copySet
	if program.copyName == "" {
		copies = &copySet{main: program, noTime: noTime, serve: serveCopy}
	}
	return program.serve(ctx, noTime, copies, func() {})
}

// serveCopy runs the daemon of another copy.
func serveCopy(ctx context.Context, copied *program, noTime bool, copies *copySet, ready func()) error {
	return copied.serve(ctx, noTime, copies, ready)
}

// serve runs the daemon of one copy. ready runs when the socket is open.
func (program *program) serve(ctx context.Context, noTime bool, copies *copySet, ready func()) error {
	dir := program.socketDir()
	lock, err := filelock.Lock(dir)
	if errors.Is(err, filelock.ErrLocked) {
		return errors.New("the daemon is already running")
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	log := newLog(program.errs, noTime, program.copyName)
	linked := linkedVault{program: program, keys: &masterKeys{}}
	service, err := daemon.New(daemon.Config{
		Vault: linked, Records: program.store, Log: log, Now: time.Now,
		Tick: program.daemonTimes.tick, Settle: program.daemonTimes.settle,
	})
	if err != nil {
		return err
	}
	listener, err := ipc.Listen(dir)
	if err != nil {
		return err
	}
	ready()
	log.Started(service.Report())
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if copies != nil {
		copies.ctx = ctx
		defer copies.group.Wait()
		if _, err := copies.scan(); err != nil {
			log.Failed("copies", err)
		}
	}
	watcher := filewatch.Watcher{
		Paths: linked.paths, Changed: service.LocalChanged, Recheck: program.daemonTimes.recheck,
		Failed: func(err error) { log.Failed("file watch", err) },
	}
	var group sync.WaitGroup
	desk := desk{program: program, linked: linked, service: service, stop: stop, started: time.Now().UTC(), copySet: copies}
	group.Go(func() { ipc.Serve(ctx, listener, desk.handle) })
	group.Go(func() { watcher.Run(ctx) })
	service.Run(ctx)
	group.Wait()
	return nil
}

func (program *program) socketDir() string { return filepath.Join(program.store.Dir, ipc.DirName) }

func (program *program) call(ctx context.Context, request ipc.Request) (status.Report, error) {
	return ipc.Call(ctx, program.socketDir(), request)
}

// tell sends a command to the daemon and prints a text after a success.
func (program *program) tell(ctx context.Context, request ipc.Request, done string) error {
	if _, err := program.call(ctx, request); err != nil {
		return err
	}
	program.printf("%s\n", done)
	return nil
}

func (program *program) pauseSync(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	return program.tell(ctx, ipc.Request{Command: ipc.Pause}, "The automatic sync is paused.")
}

func (program *program) resumeSync(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	return program.tell(ctx, ipc.Request{Command: ipc.Resume}, "The automatic sync is on.")
}

func (program *program) lock(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	return program.tell(ctx, ipc.Request{Command: ipc.Lock}, "The daemon does not have the master password now.")
}

// unlock sends the master password to the daemon. It first checks that
// there is a daemon, so the user does not type the password in vain.
func (program *program) unlock(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	if _, err := program.call(ctx, ipc.Request{Command: ipc.Status}); err != nil {
		return err
	}
	password := program.getenv(envPassword)
	if password == "" {
		var err error
		if password, err = program.secret(ctx, "Master password for the daemon"); err != nil {
			return err
		}
	}
	return program.tell(ctx, ipc.Request{Command: ipc.Unlock, Password: password},
		"The daemon keeps the master password in memory until it stops or until \"keerelay lock\".")
}

// showDaemon prints the status of the daemon.
func (program *program) showDaemon(ctx context.Context) {
	report, err := program.call(ctx, ipc.Request{Command: ipc.Status})
	if errors.Is(err, ipc.ErrNotRunning) {
		program.printf("Daemon:   not running\n")
		return
	}
	if err != nil {
		program.warnf("daemon: %v", err)
		return
	}
	program.printf("Daemon:   %s\n", report.State)
	if report.Message != "" {
		program.printf("Reason:   %s\n", strings.Join(strings.Fields(report.Message), " "))
	}
	if !report.Checked.IsZero() {
		program.printf("Checked:  %s\n", report.Checked.Local().Format(timeLayout))
	}
}

func (program *program) install(ctx context.Context) error {
	service, err := program.autostart()
	if err != nil {
		return err
	}
	path, err := service.Install(ctx)
	if err != nil {
		return err
	}
	program.printf("The daemon runs now and starts at each login.\nService: %s\n", path)
	return nil
}

func (program *program) uninstall(ctx context.Context) error {
	service, err := program.autostart()
	if err != nil {
		return err
	}
	if err := service.Uninstall(ctx); err != nil {
		return err
	}
	program.printf("The daemon stopped and does not start at login.\n")
	return nil
}

// autostart returns the service of this directory.
func (program *program) autostart() (autostart.Service, error) {
	executable, err := os.Executable()
	if err != nil {
		return autostart.Service{}, err
	}
	service, err := autostart.New(program.store.Dir, program.getenv(envDir) != "", executable)
	service.Run = program.manage
	return service, err
}

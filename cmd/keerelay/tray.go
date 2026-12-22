// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/403-html/keerelay/adapter/autostart"
	"github.com/403-html/keerelay/adapter/coredump"
	"github.com/403-html/keerelay/adapter/desktop"
	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/dialog"
	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/adapter/traymenu"
	"github.com/403-html/keerelay/adapter/uihelper"
	"github.com/403-html/keerelay/app/tray"
	"github.com/403-html/keerelay/core/status"
	coretray "github.com/403-html/keerelay/core/tray"
)

const (
	// trayCommand starts the tray client, and traySuffix names its
	// start at login.
	trayCommand = "tray"
	traySuffix  = "-tray"
	// Names of the installed programs. helperProgram has the windows.
	trayProgram   = "keerelay"
	helperProgram = "keerelay-ui"
	// trayLock has the lock, so that there is only one icon.
	trayLock = "tray"
	// retryTime is the time between two looks for the daemon.
	retryTime = 2 * time.Second
)

// tray shows the status of the daemon in the system tray. It sends all
// commands to the daemon and never syncs.
func (program *program) tray(ctx context.Context, flags *flag.FlagSet, args []string) error {
	startDaemon := flags.Bool("daemon", false, "also start the daemon if it does not run")
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	if program.copyName != "" {
		return errors.New("the tray shows all copies, so start it without -copy")
	}
	dir := program.home.Dir
	lock, err := filelock.Lock(filepath.Join(dir, trayLock))
	if errors.Is(err, filelock.ErrLocked) {
		return program.alreadyRuns(ctx, *startDaemon)
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	// The dialogs give the master password to this program.
	if err := coredump.Disable(); err != nil {
		return err
	}
	programs, err := newDesktop(dir, program.getenv(envDir) != "")
	if err != nil {
		return err
	}
	detachConsole()
	return show(ctx, dir, programs, *startDaemon)
}

// alreadyRuns tells that there is an icon. A user of the application menu
// sees no terminal, so there it opens a window.
func (program *program) alreadyRuns(ctx context.Context, byUser bool) error {
	if !byUser || program.fromDesktop == nil || !program.fromDesktop() {
		return errors.New("the icon is already in the tray")
	}
	dialogs, err := newDialogs()
	if err != nil {
		return err
	}
	text := coretray.RunningText
	if !(desktop.Desktop{}).ShowsTray() {
		text = coretray.NoTrayText
	}
	ctx, end := dialogs.Begin(ctx)
	defer end()
	return dialogs.Show(ctx, "KeeRelay", text)
}

// show runs the tray in the main goroutine until the context or the user
// ends it.
func show(ctx context.Context, dir string, programs desktop.Desktop, startDaemon bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	screen, client := &traymenu.Screen{}, ipc.Client{Dir: filepath.Join(dir, ipc.DirName)}
	dialogs, err := newDialogs()
	if err != nil {
		return err
	}
	// Without the main settings but with copies, the setup is not missing.
	copies, err := devicestore.Store{Dir: dir}.Copies()
	if err != nil {
		return err
	}
	service := tray.NewGroup(tray.GroupConfig{
		Config: tray.Config{
			Screen: screen, Dialogs: dialogs, Desktop: programs,
			Log: logProblem, Now: time.Now, Retry: retryTime, Quit: cancel,
			Version: buildVersion(), Welcome: startDaemon && len(copies) == 0,
		},
		Home: client,
		Open: func(name string) tray.Daemon {
			return ipc.Client{Dir: filepath.Join(devicestore.Store{Dir: dir}.Copy(name).Dir, ipc.DirName)}
		},
	})
	screen.Clicked = func(action coretray.Action) { service.Click(ctx, action) }
	return screen.Run(func() {
		context.AfterFunc(ctx, screen.Quit)
		if startDaemon {
			start(ctx, client, programs)
		}
		go service.Run(ctx)
	}, cancel)
}

func start(ctx context.Context, client ipc.Client, programs desktop.Desktop) {
	if _, _, err := client.Wait(ctx, 0); !errors.Is(err, status.ErrNotRunning) {
		return
	}
	if err := programs.Start(ctx); err != nil {
		logProblem("start of the daemon", err)
	}
}

func logProblem(task string, err error) {
	slog.Warn("failed", slog.String("task", task), slog.String("error", err.Error()))
}

// newDesktop finds the programs for the autostart. The tray is the
// command "keerelay tray".
func newDesktop(dir string, custom bool) (desktop.Desktop, error) {
	executable, err := os.Executable()
	if err != nil {
		return desktop.Desktop{}, err
	}
	return desktopFor(dir, custom, executable)
}

// desktopFor uses another program for the autostart than this one.
func desktopFor(dir string, custom bool, executable string) (desktop.Desktop, error) {
	service, err := autostart.New(dir, custom, executable)
	if err != nil {
		return desktop.Desktop{}, err
	}
	icon, err := autostart.New(dir, custom, executable)
	icon.Name += traySuffix
	return desktop.Desktop{Service: service, Tray: autostart.Desktop{
		Service: icon, Args: []string{trayCommand}, Registry: autostart.UserRegistry{},
	}}, err
}

// newDialogs uses the GTK windows of keerelay-ui on Linux. Without it, or
// without GTK 4, the dialogs use zenity.
func newDialogs() (tray.Dialogs, error) {
	if runtime.GOOS != "linux" {
		return dialog.Dialogs{}, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	helper := nearProgram(executable, helperProgram)
	if _, err := os.Stat(helper); err != nil {
		return dialog.Dialogs{}, nil
	}
	return uihelper.New(helper, dialog.Dialogs{}, logProblem), nil
}

// nearProgram returns the program next to this program, or the one in the
// PATH.
func nearProgram(executable, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	near := filepath.Join(filepath.Dir(executable), name)
	if _, err := os.Stat(near); err == nil {
		return near
	}
	if found, err := exec.LookPath(name); err == nil {
		return found
	}
	return near
}

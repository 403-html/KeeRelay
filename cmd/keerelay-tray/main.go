// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Command keerelay-tray shows the status of the KeeRelay daemon in the
// system tray. It sends all commands to the daemon and never syncs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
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
	// lockDir has the lock, so that there is only one icon.
	lockDir = "tray"
	// retryTime is the time between two looks for the daemon.
	retryTime = 2 * time.Second
	suffix    = "-tray"
)

func main() {
	startDaemon := flag.Bool("daemon", false, "also start the daemon if it does not run")
	flag.Parse()
	if err := run(*startDaemon); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "keerelay-tray: %v\n", err)
		os.Exit(1)
	}
}

func run(startDaemon bool) error {
	dir, err := devicestore.Find(os.Getenv)
	if err != nil {
		return err
	}
	if err := (devicestore.Store{Dir: dir}).MakeDir(); err != nil {
		return err
	}
	lock, err := filelock.Lock(filepath.Join(dir, lockDir))
	if errors.Is(err, filelock.ErrLocked) {
		return errors.New("the icon is already in the tray")
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	// The dialogs give the master password to this program.
	if err := coredump.Disable(); err != nil {
		return err
	}
	programs, err := newDesktop(dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return show(ctx, dir, programs, startDaemon)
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
	service := tray.NewGroup(tray.GroupConfig{
		Config: tray.Config{
			Screen: screen, Dialogs: dialogs, Desktop: programs,
			Log: logProblem, Now: time.Now, Retry: retryTime, Quit: cancel,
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

// newDesktop finds the programs for the autostart.
func newDesktop(dir string) (desktop.Desktop, error) {
	executable, err := os.Executable()
	if err != nil {
		return desktop.Desktop{}, err
	}
	custom := os.Getenv(devicestore.EnvDir) != ""
	service, err := autostart.New(dir, custom, nearProgram(executable, "keerelay"))
	if err != nil {
		return desktop.Desktop{}, err
	}
	icon, err := autostart.New(dir, custom, executable)
	icon.Name += suffix
	return desktop.Desktop{
		Service: service, Tray: autostart.Desktop{Service: icon, Registry: autostart.UserRegistry{}},
	}, err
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
	helper := nearProgram(executable, "keerelay-ui")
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

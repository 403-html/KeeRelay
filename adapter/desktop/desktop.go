// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package desktop opens files, shows notifications and starts programs at
// login.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"time"

	"github.com/403-html/keerelay/adapter/autostart"
)

// openTime is how long Open waits for an error of the other program.
const openTime = 3 * time.Second

// Desktop implements the tray.Desktop port.
type Desktop struct {
	// Service is the daemon.
	Service autostart.Service
	// Tray is the tray client.
	Tray autostart.Desktop
}

// Open opens a file with its default program.
func (Desktop) Open(path string) error {
	if path == "" {
		return errors.New("there is no file to open")
	}
	name, args := opener(runtime.GOOS, path)
	return launch(exec.Command(name, args...), openTime)
}

func opener(system, path string) (string, []string) {
	switch system {
	case "windows":
		// This starts no shell, so a path cannot have a command.
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", path}
	case "darwin":
		return "open", []string{"--", path}
	}
	return "xdg-open", []string{path}
}

// launch starts a program. It returns an error only if the program fails
// soon. Some programs stay open until the user closes the file.
func launch(command *exec.Cmd, limit time.Duration) error {
	if err := command.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("no program opened the file: %w", err)
		}
	case <-time.After(limit):
	}
	return nil
}

// Start starts the daemon. If there is a service manager, the daemon also
// starts at each login.
func (desktop Desktop) Start(ctx context.Context) error {
	_, err := desktop.Service.Install(ctx)
	if errors.Is(err, autostart.ErrPlatform) {
		command := exec.Command(desktop.Service.Program, "daemon")
		hide(command)
		return launch(command, openTime)
	}
	return err
}

// Logins implements the tray.Desktop port.
func (desktop Desktop) Logins() (daemon, tray, supported bool) {
	daemon, err := desktop.Service.AtLogin()
	return daemon, desktop.Tray.Enabled(), err == nil
}

// SetDaemonLogin implements the tray.Desktop port.
func (desktop Desktop) SetDaemonLogin(ctx context.Context, login bool) error {
	return desktop.Service.SetLogin(ctx, login)
}

// SetTrayLogin implements the tray.Desktop port.
func (desktop Desktop) SetTrayLogin(login bool) error { return desktop.Tray.Set(login) }

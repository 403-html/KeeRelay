// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package autostart starts the daemon when the user logs in. It makes a
// systemd user service on Linux and a launch agent on macOS.
package autostart

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/core/vault"
)

const (
	// dirMode is the mode of a new directory for the service file.
	dirMode     = 0o700
	serviceName = "keerelay"
	// nameDigits is the length of the digest in a service name.
	nameDigits = 8
)

// ErrPlatform means that the user must start the daemon in another way.
var ErrPlatform = errors.New("this system has no supported service manager. See docs/daemon.md")

// Service is the daemon of one configuration directory.
type Service struct {
	// Name is the name of the service, without an extension.
	Name string
	// Program is the absolute path of keerelay.
	Program string
	// EnvName and EnvValue are an environment variable for the daemon.
	EnvName, EnvValue string
	// Home is the home directory of the user.
	Home string
	// System is the value of runtime.GOOS.
	System string
	// Run runs a program of the service manager.
	Run func(ctx context.Context, name string, args ...string) error
}

// New returns the service for a configuration directory. A directory that
// is not the default has its own service.
func New(dir string, custom bool, program string) (Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Service{}, err
	}
	name := serviceName
	if custom {
		name += "-" + vault.Sum([]byte(dir))[:nameDigits]
	}
	// The service does not have the environment of this process.
	return Service{
		Name: name, Program: program, EnvName: devicestore.EnvDir, EnvValue: dir,
		Home: home, System: runtime.GOOS, Run: Execute,
	}, nil
}

// Execute runs a program. An error has the output of the program.
func Execute(ctx context.Context, name string, args ...string) error {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, bytes.TrimSpace(output))
	}
	return nil
}

// Install writes the service file and starts the service. It is safe to
// call it again, for example after a move of the program.
func (service Service) Install(ctx context.Context) (string, error) {
	path, err := service.path()
	if err != nil {
		return "", err
	}
	if err := service.write(path); err != nil {
		return "", err
	}
	if service.System == "darwin" {
		// This fails if the agent is not loaded, and that is not a problem.
		_ = service.Run(ctx, "launchctl", "bootout", service.target())
		return path, service.Run(ctx, "launchctl", "bootstrap", domain(), path)
	}
	for _, args := range [][]string{
		{"--user", "daemon-reload"},
		{"--user", "enable", service.Name + ".service"},
		{"--user", "restart", service.Name + ".service"},
	} {
		if err := service.Run(ctx, "systemctl", args...); err != nil {
			return path, err
		}
	}
	return path, nil
}

// write writes the service file.
func (service Service) write(path string) error {
	content := service.unit()
	if service.System == "darwin" {
		content = service.agent()
	}
	return writeFile(path, content)
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	return atomicfile.Write(path, func(out io.Writer) error {
		_, err := io.WriteString(out, content)
		return err
	})
}

// Uninstall stops the service and removes its file.
func (service Service) Uninstall(ctx context.Context) error {
	path, err := service.path()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	if service.System == "darwin" {
		// The agent is possibly not loaded. Then this is an error.
		_ = service.Run(ctx, "launchctl", "bootout", service.target())
		return os.Remove(path)
	}
	if err := service.Run(ctx, "systemctl", "--user", "disable", "--now", service.Name+".service"); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return service.Run(ctx, "systemctl", "--user", "daemon-reload")
}

func (service Service) path() (string, error) {
	switch service.System {
	case "linux":
		return filepath.Join(service.Home, ".config", "systemd", "user", service.Name+".service"), nil
	case "darwin":
		return filepath.Join(service.Home, "Library", "LaunchAgents", service.label()+".plist"), nil
	}
	return "", ErrPlatform
}

func (service Service) label() string { return "sh.fireside." + service.Name }

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func (service Service) target() string { return domain() + "/" + service.label() }

// unit returns the systemd service.
func (service Service) unit() string {
	// ExecStart also replaces "$", but Environment does not.
	program := strings.ReplaceAll(quoteUnit(service.Program), "$", "$$")
	return `[Unit]
Description=KeeRelay sync daemon

[Service]
ExecStart=` + program + ` daemon -no-time
Environment=` + quoteUnit(service.EnvName+"="+service.EnvValue) + `
Restart=on-failure
RestartSec=10
NoNewPrivileges=yes
UMask=0077
LimitCORE=0

[Install]
WantedBy=default.target
`
}

// quoteUnit quotes a value for a systemd unit file.
func quoteUnit(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "\n", `\n`).Replace(text) + `"`
}

// agent returns the launchd property list.
func (service Service) agent() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + escapeXML(service.label()) + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + escapeXML(service.Program) + `</string>
    <string>daemon</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>` + escapeXML(service.EnvName) + `</key>
    <string>` + escapeXML(service.EnvValue) + `</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key>
  <integer>10</integer>
  <key>HardResourceLimits</key>
  <dict><key>Core</key><integer>0</integer></dict>
</dict>
</plist>
`
}

func escapeXML(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text))
	return out.String()
}

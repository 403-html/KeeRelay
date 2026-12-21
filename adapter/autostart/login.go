// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package autostart

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// AtLogin reports if the daemon starts at login. It returns ErrPlatform
// on a system without support.
func (service Service) AtLogin() (bool, error) {
	path, err := service.path()
	if err != nil {
		return false, err
	}
	if service.System == "linux" {
		// systemd makes this link when it enables the service.
		path = filepath.Join(filepath.Dir(path), "default.target.wants", service.Name+".service")
	}
	return exists(path), nil
}

// SetLogin changes what happens at the next login. It does not start or
// stop the daemon now.
func (service Service) SetLogin(ctx context.Context, login bool) error {
	path, err := service.path()
	if err != nil {
		return err
	}
	if login {
		if err := service.write(path); err != nil {
			return err
		}
	}
	if service.System == "darwin" {
		if login {
			return nil
		}
		return os.Remove(path)
	}
	if !login {
		return service.Run(ctx, "systemctl", "--user", "disable", service.Name+".service")
	}
	if err := service.Run(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	return service.Run(ctx, "systemctl", "--user", "enable", service.Name+".service")
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Desktop starts a program with a window or an icon at login. It is not a
// service, because it needs the desktop of the user.
type Desktop struct {
	// Service has the name, the program and the environment.
	Service
	// Args come after the program, for example "tray".
	Args []string
	// Registry is the list of programs on Windows.
	Registry Registry
}

// Registry is the list of programs that Windows starts at login.
type Registry interface {
	Has(name string) bool
	Set(name, command string) error
	Delete(name string) error
}

// Enabled reports if the program starts at login.
func (desktop Desktop) Enabled() bool {
	if desktop.System == "windows" {
		return desktop.Registry.Has(desktop.Name)
	}
	return exists(desktop.file())
}

// Set changes if the program starts at login.
func (desktop Desktop) Set(login bool) error {
	if desktop.System == "windows" {
		if login {
			return desktop.Registry.Set(desktop.Name, `"`+desktop.Program+`" `+strings.Join(append(desktop.Args, "-daemon"), " "))
		}
		return desktop.Registry.Delete(desktop.Name)
	}
	if login {
		return writeFile(desktop.file(), desktop.content())
	}
	err := os.Remove(desktop.file())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (desktop Desktop) file() string {
	if desktop.System == "darwin" {
		return filepath.Join(desktop.Home, "Library", "LaunchAgents", desktop.label()+".plist")
	}
	return filepath.Join(desktop.Home, ".config", "autostart", desktop.Name+".desktop")
}

func (desktop Desktop) content() string {
	if desktop.System == "darwin" {
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + escapeXML(desktop.label()) + `</string>
  <key>ProgramArguments</key>
  <array>` + desktop.plistArgs() + `</array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>` + escapeXML(desktop.EnvName) + `</key>
    <string>` + escapeXML(desktop.EnvValue) + `</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
</dict>
</plist>
`
	}
	return `[Desktop Entry]
Type=Application
Name=KeeRelay
Comment=Sync status of the KeePass database
Exec=env ` + quoteExec(desktop.EnvName+"="+desktop.EnvValue) + " " + desktop.execArgs() + `
Terminal=false
`
}

// plistArgs has the program and its arguments for a launch agent.
func (desktop Desktop) plistArgs() string {
	var out strings.Builder
	for _, arg := range append([]string{desktop.Program}, desktop.Args...) {
		out.WriteString("<string>" + escapeXML(arg) + "</string>")
	}
	return out.String()
}

// execArgs has the program and its arguments for a desktop entry.
func (desktop Desktop) execArgs() string {
	var quoted []string
	for _, arg := range append([]string{desktop.Program}, desktop.Args...) {
		quoted = append(quoted, quoteExec(arg))
	}
	return strings.Join(quoted, " ")
}

// quoteExec quotes an argument of a desktop entry. The file format and the
// Exec key each have their own escape rule for a backslash.
func quoteExec(text string) string {
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`, "%", "%%").Replace(text)
	return `"` + strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(quoted) + `"`
}

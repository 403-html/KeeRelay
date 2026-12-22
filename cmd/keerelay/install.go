// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/autostart"
	"github.com/403-html/keerelay/adapter/desktop"
)

// Modes of the installed programs and of new directories.
const (
	programMode = 0o755
	binMode     = 0o755
)

// installPrograms copies the programs to ~/.local/bin and adds KeeRelay to the
// application menu. It needs no root, and it is safe to run it again.
func (program *program) installPrograms(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("install supports only Linux. Keep keerelay in a folder that stays")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return program.installFrom(ctx, executable, home)
}

func (program *program) installFrom(ctx context.Context, executable, home string) error {
	bin := filepath.Join(home, ".local", "bin")
	target := filepath.Join(bin, trayProgram)
	if err := os.MkdirAll(bin, binMode); err != nil {
		return err
	}
	if err := copyProgram(executable, target); err != nil {
		return err
	}
	helper := filepath.Join(filepath.Dir(executable), helperProgram)
	err := copyProgram(helper, filepath.Join(bin, helperProgram))
	if errors.Is(err, os.ErrNotExist) {
		program.warnf("%s is not next to keerelay, so the windows use zenity", helperProgram)
	} else if err != nil {
		return err
	}
	data := program.getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	if err := (autostart.AppMenu{Program: target, Data: data}).Write(); err != nil {
		return err
	}
	program.printf("Installed %s in %s.\n", buildVersion(), bin)
	if !slices.Contains(filepath.SplitList(program.getenv("PATH")), bin) {
		program.printf("%s is not in your PATH. The application menu works without it.\n"+
			"For the terminal, add this line to ~/.bashrc or ~/.zshrc:\n  export PATH=\"$HOME/.local/bin:$PATH\"\n", bin)
	}
	programs, err := desktopFor(program.home.Dir, program.getenv(envDir) != "", target)
	if err != nil {
		return err
	}
	return program.refreshLogins(ctx, programs)
}

// refreshLogins moves the start at login to the installed program. A
// daemon with a service starts again with the new version.
func (program *program) refreshLogins(ctx context.Context, programs desktop.Desktop) error {
	daemon, tray, _ := programs.Logins()
	if tray {
		if err := programs.SetTrayLogin(true); err != nil {
			return err
		}
	}
	if daemon {
		if err := programs.Start(ctx); err != nil {
			return fmt.Errorf("the programs are installed, but the daemon did not start again: %w", err)
		}
		program.printf("The daemon runs the new version.\n")
	}
	program.printf("Open KeeRelay from the application menu. If its icon is already in the tray, click Quit there first.\n")
	return nil
}

// copyProgram replaces the target with a rename, because the old program
// can still run.
func copyProgram(source, target string) error {
	err := atomicfile.CheckOutput(target, source)
	if errors.Is(err, atomicfile.ErrSameFile) {
		return nil
	}
	if err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = input.Close() }()
	return atomicfile.WriteChecked(target, func(out io.Writer) error {
		_, err := io.Copy(out, input)
		return err
	}, func(file *os.File) error { return file.Chmod(programMode) })
}

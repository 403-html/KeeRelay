// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/release"
)

// updateTime is the limit for the downloads of an update.
const updateTime = 10 * time.Minute

// clientPrograms are the programs in the archive for Linux.
var clientPrograms = []string{trayProgram, helperProgram}

// update installs the release of a channel. Nothing else in
// KeeRelay looks for a new version, so only the user starts a connection
// to GitHub.
func (program *program) update(ctx context.Context, flags *flag.FlagSet, args []string) error {
	channel := flags.String("channel", "", "latest or edge. config.yaml keeps it, and the default is latest")
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("update supports only Linux. Download the new archive from the releases on GitHub")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return program.updateFrom(ctx, release.Channel(*channel), executable, home)
}

func (program *program) updateFrom(ctx context.Context, typed release.Channel, executable, home string) error {
	bin := filepath.Join(home, ".local", "bin")
	installed := filepath.Join(bin, trayProgram)
	if !errors.Is(atomicfile.CheckOutput(installed, executable), atomicfile.ErrSameFile) {
		return fmt.Errorf("update changes only %s. Run \"%s install\" first", installed, executable)
	}
	dir, err := os.MkdirTemp("", "keerelay-update-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithTimeout(ctx, updateTime)
	defer cancel()
	channel, err := program.download(ctx, typed, dir)
	if err != nil {
		return fmt.Errorf("nothing is installed: %w", err)
	}
	if err := program.saveChannel(ctx, typed); err != nil {
		return err
	}
	if sameFiles(dir, bin, clientPrograms) {
		program.printf("You already have the newest build of the %s channel.\n", channel)
		return nil
	}
	// The new program knows best how to install itself.
	command := exec.CommandContext(ctx, filepath.Join(dir, trayProgram), "install")
	command.Stdout, command.Stderr = program.out, program.errs
	return command.Run()
}

// saveChannel writes a typed channel to config.yaml for the next update.
func (program *program) saveChannel(ctx context.Context, typed release.Channel) error {
	if typed == "" {
		return nil
	}
	// The daemon can change the settings at the same time.
	unlock, err := program.waitLock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	config, err := program.home.LoadConfig()
	if err != nil || config.Channel == string(typed) {
		return err
	}
	config.Channel = string(typed)
	return program.home.SaveConfig(config)
}

// download gets the programs of the typed channel, or else of the channel
// in config.yaml.
func (program *program) download(ctx context.Context, typed release.Channel, dir string) (release.Channel, error) {
	config, err := program.home.LoadConfig()
	if err != nil {
		return "", err
	}
	channel := cmp.Or(typed, release.Channel(config.Channel), release.Latest)
	source := release.Source{Client: &http.Client{Transport: program.web}, Files: release.Files, Newest: release.Newest}
	tag, err := source.Tag(ctx, channel)
	if err != nil {
		return channel, err
	}
	program.printf("Downloading %s from the %s channel.\n", tag, channel)
	if channel == release.Edge {
		program.printf("Caution: an edge build is not a tested release.\n")
	}
	return channel, source.Fetch(ctx, tag, "linux-"+runtime.GOARCH, dir, clientPrograms)
}

// sameFiles reports if both directories have the same programs.
func sameFiles(left, right string, names []string) bool {
	for _, name := range names {
		one, err := os.ReadFile(filepath.Join(left, name))
		two, otherErr := os.ReadFile(filepath.Join(right, name))
		if err != nil || otherErr != nil || !bytes.Equal(one, two) {
			return false
		}
	}
	return true
}

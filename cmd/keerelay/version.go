// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"flag"
	"runtime/debug"
)

// shortCommit is the length of a commit in the version.
const shortCommit = 12

// version shows which build this is.
func (program *program) version(_ context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	program.printf("keerelay %s\n", buildVersion())
	return nil
}

// buildVersion returns the commit and its date, for example
// "1377752ab012 (2026-12-22)".
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return versionOf(nil)
	}
	return versionOf(info.Settings)
}

func versionOf(settings []debug.BuildSetting) string {
	values := map[string]string{}
	for _, setting := range settings {
		values[setting.Key] = setting.Value
	}
	commit := values["vcs.revision"]
	if commit == "" {
		return "unknown"
	}
	text := commit[:min(shortCommit, len(commit))]
	if values["vcs.modified"] == "true" {
		text += "-dirty"
	}
	if date := values["vcs.time"]; len(date) >= len("2006-01-02") {
		text += " (" + date[:len("2006-01-02")] + ")"
	}
	return text
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// hookInput is the part of a Claude Code PreToolUse event that we read.
type hookInput struct {
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// hookRE matches shell commands that make commits, PRs or issues.
var hookRE = regexp.MustCompile(`git\s+commit|/pulls|/issues|gh\s+(pr|issue)\s`)

// fileRE matches file arguments, for example body=@pr.md or -F msg.txt.
var fileRE = regexp.MustCompile(`(?:\s-F\s+(?:[\w.-]+=@)?|=@|--file[= ])("[^"]+"|'[^']+'|\S+)`)

// trailerAnyRE matches forbidden trailers anywhere, also inside -m "...".
var trailerAnyRE = regexp.MustCompile(`(?i)(co-authored-by|claude-session):`)

// runHook blocks a Bash command with forbidden text in it or in its files.
// It returns the exit code: 0 allows the command, 2 blocks it.
func runHook(input io.Reader, errOut io.Writer, read func(string) ([]byte, error)) int {
	var hook hookInput
	if err := json.NewDecoder(input).Decode(&hook); err != nil {
		return exitOK
	}
	problems := checkCommand(hook.ToolInput.Command, read)
	for _, problem := range problems {
		_, _ = fmt.Fprintln(errOut, "conventions:", problem)
	}
	if len(problems) > 0 {
		return exitBlock
	}
	return exitOK
}

func checkCommand(cmd string, read func(string) ([]byte, error)) []string {
	if !hookRE.MatchString(cmd) {
		return nil
	}
	text := cmd
	for _, match := range fileRE.FindAllStringSubmatch(cmd, -1) {
		if data, err := read(strings.Trim(match[1], `"'`)); err == nil {
			text += "\n" + string(data)
		}
	}
	problems := checkBody(text)
	if match := trailerAnyRE.FindString(text); match != "" {
		problems = append(problems, fmt.Sprintf("forbidden %q line", match))
	}
	return problems
}

// checkMessageFile checks a commit message file, as git passes it to
// the commit-msg hook. Comment lines are not part of the message.
func checkMessageFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return checkMessage("commit", strings.Join(lines, "\n")), nil
}

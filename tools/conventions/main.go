// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Command conventions checks project rules that linters do not check.
// Use: conventions code [dir] | commits <range> | message <file> |
// title <text> | body <text> | branch <name> | hook.
package main

import (
	"fmt"
	"os"
)

// commands maps a command name to its check. arg is "" if not given.
var commands = map[string]func(arg string) ([]string, error){
	"code": func(arg string) ([]string, error) {
		if arg == "" {
			arg = "."
		}
		return checkCode(arg)
	},
	"commits": checkCommits,
	"title": func(arg string) ([]string, error) {
		return checkSubject("title", arg), nil
	},
	"branch": func(arg string) ([]string, error) {
		return checkBranch(arg), nil
	},
	"body": func(arg string) ([]string, error) {
		return checkBody(arg), nil
	},
	"message": checkMessageFile,
}

// Exit codes of conventions. The hook blocks a command with exitBlock.
const (
	exitOK     = 0
	exitFailed = 1
	exitBlock  = 2
	exitUsage  = 2
)

// maxArgs is the number of arguments after the program name: a command
// and its argument.
const maxArgs = 2

func main() {
	args := os.Args[1:]
	if len(args) > maxArgs {
		args = nil
	}
	padded := append(args, "", "")
	name, arg := padded[0], padded[1]
	if name == "hook" && len(args) == 1 {
		os.Exit(runHook(os.Stdin, os.Stderr, os.ReadFile))
	}
	if commands[name] == nil {
		fmt.Fprintln(os.Stderr, "usage: conventions code|commits|message|title|body|branch <arg> | hook")
		os.Exit(exitUsage)
	}
	problems, err := commands[name](arg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "conventions:", err)
		os.Exit(exitFailed)
	}
	for _, problem := range problems {
		fmt.Println(problem)
	}
	if len(problems) > 0 {
		os.Exit(exitFailed)
	}
}

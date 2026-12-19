// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// Limits for commit messages and pull request titles.
const (
	maxSubject  = 72
	maxBodyRows = 5
	shortHash   = 12
)

var subjectRE = regexp.MustCompile(`^(feat|fix|docs|chore)(\([a-z0-9-]+\))?: \S`)

// forbiddenRE matches trailers that commits must not have.
var forbiddenRE = regexp.MustCompile(`(?im)^(co-authored-by|claude-session):`)

// checkCommits checks each commit message in a git revision range.
func checkCommits(rng string) ([]string, error) {
	out, err := exec.Command("git", "log", "--format=%H%x00%B%x01", rng).Output()
	if err != nil {
		return nil, fmt.Errorf("git log %s: %w", rng, err)
	}
	var problems []string
	for _, rec := range strings.Split(string(out), "\x01") {
		hash, msg, ok := strings.Cut(strings.TrimSpace(rec), "\x00")
		if ok {
			problems = append(problems, checkMessage(hash[:shortHash], msg)...)
		}
	}
	return problems, nil
}

func checkMessage(id, msg string) []string {
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	problems := checkSubject(id, lines[0])
	if match := forbiddenRE.FindString(msg); match != "" {
		problems = append(problems, fmt.Sprintf("%s: has a forbidden %q line", id, match))
	}
	if rows := bodyRows(lines[1:]); rows > maxBodyRows {
		problems = append(problems, fmt.Sprintf("%s: body has %d lines, max %d", id, rows, maxBodyRows))
	}
	return problems
}

// checkSubject checks a commit subject or a pull request title.
func checkSubject(id, subject string) []string {
	var problems []string
	if !subjectRE.MatchString(subject) {
		problems = append(problems, fmt.Sprintf(
			"%s: %q must start with feat:, fix:, docs: or chore:", id, subject))
	}
	if len(subject) > maxSubject {
		problems = append(problems, fmt.Sprintf("%s: subject has %d chars, max %d", id, len(subject), maxSubject))
	}
	return problems
}

// bodyRows counts the non-empty body lines. Trailers do not count.
func bodyRows(lines []string) int {
	count := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !isTrailer(line) {
			count++
		}
	}
	return count
}

var branchRE = regexp.MustCompile(`^(feat|fix|docs|chore)/[a-z0-9]+(-[a-z0-9]+)*$`)

// checkBranch checks a branch name. The main branch is allowed.
func checkBranch(name string) []string {
	if name == "main" || branchRE.MatchString(name) {
		return nil
	}
	return []string{fmt.Sprintf("branch %q must be type/name, for example feat/merge-engine", name)}
}

// bodyRE matches lines that PR text must not have.
var bodyRE = regexp.MustCompile(`(?im)^.*(_requested by \*\*|` +
	`generated (with|by) \[claude code\]|claude\.ai/code/session_).*$`)

// checkBody checks the text of a pull request.
func checkBody(body string) []string {
	var problems []string
	for _, match := range bodyRE.FindAllString(body, -1) {
		problems = append(problems, fmt.Sprintf("body: forbidden line %q", match))
	}
	return problems
}

var trailerRE = regexp.MustCompile(`^[A-Za-z-]+: \S`)

func isTrailer(line string) bool { return trailerRE.MatchString(line) }

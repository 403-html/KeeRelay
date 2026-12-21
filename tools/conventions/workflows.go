// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

const workflowDir = ".github/workflows"

var (
	usesRE = regexp.MustCompile(`^\s*(?:-\s+)?uses:\s*(\S+)`)
	// pinnedRE is an action at a commit. A tag can move to other code.
	pinnedRE = regexp.MustCompile(`@[0-9a-f]{40}$`)
)

// checkWorkflow finds actions without a commit. An action of this
// repository starts with "./" and needs none.
func checkWorkflow(path string) ([]string, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var problems []string
	for i, line := range strings.Split(string(src), "\n") {
		match := usesRE.FindStringSubmatch(line)
		if match == nil || strings.HasPrefix(match[1], "./") || pinnedRE.MatchString(match[1]) {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s:%d: pin %s to a commit SHA", path, i+1, match[1]))
	}
	return problems, nil
}

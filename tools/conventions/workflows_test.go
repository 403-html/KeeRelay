// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckWorkflow(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(workflowDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	src := "steps:\n  - uses: owner/tag@v7\n  - uses: owner/good@" + strings.Repeat("a1", 20) +
		" # v7.0.1\n  - uses: ./local\n  - name: other\n    uses: owner/branch@main\n"
	if err := os.WriteFile(filepath.Join(dir, "ci.yml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := checkCode(root)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(problems, "\n")
	if len(problems) != 2 || !strings.Contains(all, "ci.yml:2: pin owner/tag@v7") ||
		!strings.Contains(all, "ci.yml:6: pin owner/branch@main") {
		t.Fatalf("problems:\n%s", all)
	}
}

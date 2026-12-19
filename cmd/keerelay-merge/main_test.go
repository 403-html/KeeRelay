// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"path/filepath"
	"testing"
)

func TestRunNeedsInputs(t *testing.T) {
	if code := run(nil); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunMergesFiles(t *testing.T) {
	t.Setenv("KEERELAY_PASSWORD", "abcdefg12345678")
	input := "../../third_party/gokeepasslib/tests/kdbx4/example.kdbx"
	dir := t.TempDir()
	code := run([]string{"-base", input, "-local", input, "-remote", input,
		"-out", filepath.Join(dir, "m.kdbx"), "-report", filepath.Join(dir, "r.json")})
	if code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
}

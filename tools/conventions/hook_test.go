// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hookEvent(cmd string) io.Reader {
	data, _ := json.Marshal(map[string]any{"tool_input": map[string]string{"command": cmd}})
	return strings.NewReader(string(data))
}

func TestRunHook(t *testing.T) {
	files := map[string]string{
		"/tmp/bad.md":  "Summary\n_Requested by **Tim**_",
		"/tmp/good.md": "Summary",
		"msg.txt":      "feat: x\n\nCo-Authored-By: A <a@b>",
	}
	read := func(path string) ([]byte, error) {
		if content, ok := files[path]; ok {
			return []byte(content), nil
		}
		return nil, errors.New("missing")
	}
	cases := map[string]int{
		"ls -la": 0,
		"gh api repos/o/r/pulls -F body=@/tmp/good.md":                                   0,
		"gh api repos/o/r/pulls -F body=@/tmp/bad.md":                                    2,
		"gh api -X PATCH repos/o/r/pulls/1 -f body='x https://claude.ai/code/session_1'": 2,
		"git commit -F msg.txt":                                                          2,
		`git commit -m "feat: x" -m "Claude-Session: y"`:                                 2,
		`git commit -m "feat: x"`:                                                        0,
	}
	for cmd, want := range cases {
		var errOut strings.Builder
		if got := runHook(hookEvent(cmd), &errOut, read); got != want {
			t.Errorf("%q: exit %d, want %d (%s)", cmd, got, want, errOut.String())
		}
	}
}

func TestCheckMessageFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
	msg := "fix: x\n# Please enter the commit message\n# Co-Authored-By: is a comment\n"
	if err := os.WriteFile(path, []byte(msg), 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := checkMessageFile(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("problems %v, err %v", problems, err)
	}
}

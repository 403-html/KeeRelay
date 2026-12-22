// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

// Package release_test runs the release scripts with a fake gh, because
// the workflow runs only after a merge.
package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeGH writes its arguments to a file and knows a small repository.
const fakeGH = `#!/usr/bin/env bash
echo "$*" >> "$CALLS"
case "$*" in
  *commits/main*) echo head ;;
  *compare/main*) echo "$STATUS" ;;
  *compare/*) echo "- fix: one" ;;
  *git/refs/tags/*--jq*) echo old ;;
  "release view"*assets*) printf '%s\n' old.tar.gz new.tar.gz ;;
  "release view"*) exit "$MISSING" ;;
  *--notes-file*) cat "${@: -1}" >> "$CALLS" ;;
esac
`

type result struct {
	output, calls string
	err           error
}

func run(t *testing.T, script string, env ...string) result {
	t.Helper()
	dir := t.TempDir()
	path, err := filepath.Abs(script)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dist"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"gh": fakeGH, "dist/new.tar.gz": "new", "calls": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(dir, "calls")
	command := exec.Command("bash", path)
	command.Dir = dir
	command.Env = append([]string{
		"PATH=" + dir + ":" + os.Getenv("PATH"), "CALLS=" + calls, "GH_REPO=me/app", "STATUS=behind", "MISSING=0",
	}, env...)
	output, err := command.CombinedOutput()
	log, readErr := os.ReadFile(calls)
	if readErr != nil {
		t.Fatal(readErr)
	}
	return result{string(output), string(log), err}
}

func TestPlan(t *testing.T) {
	const image = "ghcr.io/403-html/keerelay-server:"
	for _, test := range []struct {
		ref, sha, status, want string
	}{
		{"refs/heads/feat/v1.0.0", "0123456789abcdef", "", "channel=\nversion=\nname=0123456789ab\ntags=\n"},
		{"refs/heads/main", "head", "", "channel=edge\nversion=\nname=edge\ntags=" + image + "sha-head," + image + "edge\n"},
		{"refs/heads/main", "older", "", "channel=edge\nversion=\nname=edge\ntags=" + image + "sha-older\n"},
		{"refs/tags/v0.2.0", "aa", "behind", "channel=latest\nversion=v0.2.0\nname=v0.2.0\ntags=" + image + "v0.2.0," + image + "latest\n"},
		{"refs/tags/v0.2.0", "aa", "ahead", ""},
		{"refs/tags/v0.2.0", "aa", "diverged", ""},
		{"refs/tags/v0.2.0-beta.1", "aa", "behind", ""},
	} {
		got := run(t, "plan.sh", "GITHUB_REF="+test.ref, "GITHUB_SHA="+test.sha, "STATUS="+test.status)
		if (got.err == nil) != (test.want != "") || (test.want != "" && got.output != test.want) {
			t.Errorf("%s %s: %v\n%s", test.ref, test.status, got.err, got.output)
		}
	}
}

func TestPublish(t *testing.T) {
	for name, test := range map[string]struct {
		env        []string
		want, deny []string
	}{
		"edge": {[]string{"CHANNEL=edge", "VERSION=", "GITHUB_SHA=head"},
			[]string{"PATCH repos/me/app/git/refs/tags/edge -f sha=head", "release edit edge --prerelease",
				"**Built:** " + time.Now().UTC().Format("2006-01-02 "), " UTC from head\n", "- fix: one",
				"release upload edge dist/new.tar.gz --clobber", "delete-asset edge old.tar.gz"},
			[]string{"release create", "delete-asset edge new.tar.gz"}},
		"first edge": {[]string{"CHANNEL=edge", "VERSION=", "GITHUB_SHA=head", "MISSING=1"},
			[]string{"release create edge --prerelease --target head"}, []string{"PATCH", "release edit"}},
		"old edge": {[]string{"CHANNEL=edge", "VERSION=", "GITHUB_SHA=older"}, nil, []string{"PATCH", "release"}},
		"version": {[]string{"CHANNEL=latest", "VERSION=v0.2.0", "GITHUB_SHA=aa"},
			[]string{"release create v0.2.0 --verify-tag --latest --title v0.2.0 --generate-notes dist/new.tar.gz"},
			[]string{"PATCH", "--prerelease", "delete-asset", "upload"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := run(t, "publish.sh", test.env...)
			if got.err != nil {
				t.Fatalf("%v: %s", got.err, got.output)
			}
			if call := first(test.want, func(call string) bool { return !strings.Contains(got.calls, call) }); call != "" {
				t.Errorf("no call %q in\n%s", call, got.calls)
			}
			if call := first(test.deny, func(call string) bool { return strings.Contains(got.calls, call) }); call != "" {
				t.Errorf("call %q in\n%s", call, got.calls)
			}
		})
	}
}

// first returns the first call that is wrong, or an empty text.
func first(calls []string, wrong func(string) bool) string {
	if index := slices.IndexFunc(calls, wrong); index >= 0 {
		return calls[index]
	}
	return ""
}

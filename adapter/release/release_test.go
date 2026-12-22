// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package release_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/403-html/keerelay/adapter/release"
)

// files answers each request from memory, without a network.
type files map[string][]byte

func (files files) RoundTrip(request *http.Request) (*http.Response, error) {
	answer := httptest.NewRecorder()
	if data, ok := files[request.URL.String()]; ok {
		_, _ = answer.Write(data)
	} else {
		answer.WriteHeader(http.StatusNotFound)
	}
	return answer.Result(), nil
}

func pack(t *testing.T, contents map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	plain := gzip.NewWriter(&out)
	archive := tar.NewWriter(plain)
	for name, content := range contents {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), plain.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sums(data []byte, name string) []byte {
	return fmt.Appendf(nil, "%064d  other.tar.gz\n%x  %s\n", 0, sha256.Sum256(data), name)
}

func TestFetch(t *testing.T) {
	good := pack(t, map[string]string{"keerelay-v1-linux/one": "1", "keerelay-v1-linux/two": "2", "keerelay-v1-linux/LICENSE": "x", "../../one": "bad"})
	partial := pack(t, map[string]string{"keerelay-v1-linux/one": "1", "two": "2"})
	for name, test := range map[string]struct {
		files files
		want  string
	}{
		"good":           {files{"https://host/v1/keerelay-v1-linux.tar.gz": good, "https://host/v1/SHA256SUMS": sums(good, "keerelay-v1-linux.tar.gz")}, ""},
		"changed":        {files{"https://host/v1/keerelay-v1-linux.tar.gz": good, "https://host/v1/SHA256SUMS": sums(partial, "keerelay-v1-linux.tar.gz")}, "checksum"},
		"no checksum":    {files{"https://host/v1/keerelay-v1-linux.tar.gz": good, "https://host/v1/SHA256SUMS": sums(good, "new-keerelay-v1-linux.tar.gz")}, "checksum"},
		"no sums":        {files{"https://host/v1/keerelay-v1-linux.tar.gz": good}, "not found"},
		"no archive":     {files{"https://host/v1/SHA256SUMS": sums(good, "keerelay-v1-linux.tar.gz")}, "not found"},
		"no program":     {files{"https://host/v1/keerelay-v1-linux.tar.gz": partial, "https://host/v1/SHA256SUMS": sums(partial, "keerelay-v1-linux.tar.gz")}, "no two"},
		"not an archive": {files{"https://host/v1/keerelay-v1-linux.tar.gz": []byte("x"), "https://host/v1/SHA256SUMS": sums([]byte("x"), "keerelay-v1-linux.tar.gz")}, "EOF"},
		"too large":      {files{"https://host/v1/SHA256SUMS": bytes.Repeat([]byte("x"), 1<<20)}, "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := release.Source{Client: &http.Client{Transport: test.files}, Files: "https://host/"}
			err := source.Fetch(t.Context(), "v1", "linux", dir, []string{"one", "two"})
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Errorf("error %v, want %q", err, test.want)
				}
				return
			}
			one, oneErr := os.ReadFile(filepath.Join(dir, "one"))
			entries, listErr := os.ReadDir(dir)
			if err := errors.Join(err, oneErr, listErr); err != nil || string(one) != "1" || len(entries) != 2 {
				t.Errorf("program %q, files %v: %v", one, entries, err)
			}
		})
	}
}

func TestTag(t *testing.T) {
	for _, test := range []struct {
		channel release.Channel
		// answer is empty if there is no version.
		answer, want, problem string
	}{
		{release.Edge, "", "edge", ""},
		{release.Latest, "", "", "no version yet"},
		{release.Latest, `{"tag_name":"v0.10.0"}`, "v0.10.0", ""},
		{release.Latest, `{"tag_name":"../v0.10.0"}`, "", "not a version"},
		{release.Latest, `"`, "", "newest release"},
		{"beta", "", "", "latest or edge"},
	} {
		answers := files{}
		if test.answer != "" {
			answers["https://host/latest"] = []byte(test.answer)
		}
		source := release.Source{Newest: "https://host/latest", Client: &http.Client{Transport: answers}}
		got, err := source.Tag(t.Context(), test.channel)
		if got != test.want || (err == nil) != (test.problem == "") || (err != nil && !strings.Contains(err.Error(), test.problem)) {
			t.Errorf("%s of %s: %q, %v", test.channel, test.answer, got, err)
		}
	}
}

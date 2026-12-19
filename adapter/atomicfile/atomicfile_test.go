// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package atomicfile_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/403-html/keerelay/adapter/atomicfile"
)

func TestWriteKeepsOldFileOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := atomicfile.Write(path, func(writer io.Writer) error {
		_, _ = writer.Write([]byte("partial"))
		return errors.New("fail")
	})
	if err == nil {
		t.Fatal("no error")
	}
	data, _ := os.ReadFile(path)
	entries, _ := os.ReadDir(filepath.Dir(path))
	if string(data) != "old" || len(entries) != 1 {
		t.Fatal("old file changed or temp file left")
	}
}

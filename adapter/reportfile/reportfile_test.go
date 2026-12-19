// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package reportfile_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/reportfile"
	"github.com/403-html/keerelay/core/merge"
)

func TestSaveWritesJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "merge-report.json")
	report := merge.NewReport(merge.Plan{}, merge.Labels{})
	if err := (reportfile.Store{}).Save(report, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got merge.Report
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != merge.ReportVersion || got.Sides.Local != string(merge.Local) {
		t.Fatalf("report %+v does not match", got)
	}
}

func TestSaveRefusesInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "base.kdbx")
	report := merge.NewReport(merge.Plan{}, merge.Labels{})
	err := (reportfile.Store{}).Save(report, path, path)
	if !errors.Is(err, atomicfile.ErrSameFile) {
		t.Fatalf("err %v, want ErrSameFile", err)
	}
}

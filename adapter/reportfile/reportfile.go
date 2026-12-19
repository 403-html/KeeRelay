// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package reportfile writes merge reports as JSON files. It is the
// adapter for the app.Reports port.
package reportfile

import (
	"encoding/json"
	"io"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/core/merge"
)

// Store writes report files. It implements the app.Reports port.
type Store struct{}

// Save writes report to path. It refuses to write to any path in inputs.
func (store Store) Save(report merge.Report, path string, inputs ...string) error {
	if err := atomicfile.CheckOutput(path, inputs...); err != nil {
		return err
	}
	return atomicfile.Write(path, func(writer io.Writer) error {
		return Encode(writer, report)
	})
}

// CheckOutput returns an error if out is the same file as an input.
func (store Store) CheckOutput(out string, inputs ...string) error {
	return atomicfile.CheckOutput(out, inputs...)
}

// Encode writes the report as indented JSON.
func Encode(writer io.Writer, report merge.Report) error {
	enc := json.NewEncoder(writer)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package app_test

import (
	"testing"

	"github.com/403-html/keerelay/app"
	"github.com/403-html/keerelay/core/merge"
)

// TestReportNotOut checks that the report cannot replace the merged database.
func TestReportNotOut(t *testing.T) {
	env := newEnv(t, newBase(t))
	paths := app.Paths{Base: env.base, Local: env.home, Remote: env.travel,
		Out: env.out, Report: env.out}
	if _, err := mergeFiles(paths, creds(), merge.Options{}); err == nil {
		t.Fatal("merge accepts a report path equal to the output path")
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/vault"
)

func TestFullStorageRunsTheCleanup(t *testing.T) {
	fix := newFixture(t)
	fix.fill(t, fix.writer, 3)
	fix.service.config.MaxStorage = 2
	// Each revision has 1 byte. The cleanup keeps only the latest.
	rev := fix.mustUpload(t, fix.writer, "d", after(3))
	if rev.Number != 4 || !slices.Equal(numbers(fix), []uint64{3, 4}) {
		t.Fatalf("revisions = %v", numbers(fix))
	}
}

func TestFullStorageRejectsTheUpload(t *testing.T) {
	fix := newFixture(t)
	fix.fill(t, fix.writer, 1)
	fix.service.config.MaxStorage = 2
	if _, err := fix.service.Upload(upload(fix.writer, "big", after(1))); !errors.Is(err, vault.ErrFull) {
		t.Fatalf("Upload() error = %v", err)
	}
	if _, err := fix.service.Restore(fix.writer, 1, after(1)); err != nil {
		t.Fatalf("Restore() of 1 byte error = %v", err)
	}
	fix.service.config.Retention.Enabled = false
	if _, err := fix.service.Restore(fix.writer, 1, after(2)); !errors.Is(err, vault.ErrFull) {
		t.Fatalf("Restore() error = %v", err)
	}
}

func TestFullStorageReportsCleanupErrors(t *testing.T) {
	fix := newFixture(t)
	fix.fill(t, fix.writer, 2)
	fix.service.config.MaxStorage = 2
	fix.revisions.failDelete = true
	if _, err := fix.service.Upload(upload(fix.writer, "c", after(2))); !errors.Is(err, errBoom) {
		t.Fatalf("Upload() error = %v", err)
	}
}

func TestUploadKeepsARevisionWhenTheBaseFails(t *testing.T) {
	fix := newFixture(t)
	logs := &bytes.Buffer{}
	fix.service.config.Logger = slog.New(slog.NewTextHandler(logs, nil))
	fix.devices.failSave = true
	rev, err := fix.service.Upload(upload(fix.writer, "one", create()))
	if err != nil || rev.Number != 1 {
		t.Fatalf("Upload() = %+v, %v", rev, err)
	}
	if !strings.Contains(logs.String(), "the merge base was not saved") {
		t.Fatalf("logs = %s", logs)
	}
}

func TestNewDropsLogsWithoutALogger(t *testing.T) {
	service, err := New(Config{}, newMemRevisions(), &memDevices{}, &recorder{})
	if err != nil || service.config.Logger == nil {
		t.Fatalf("New() = %v, %v", service, err)
	}
}

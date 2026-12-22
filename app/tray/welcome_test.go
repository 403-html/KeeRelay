// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	app "github.com/403-html/keerelay/app/tray"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
)

// TestWelcome opens the setup one time after the user started the program,
// and warns if the desktop shows no icon.
func TestWelcome(t *testing.T) {
	setup := status.Report{State: status.Error, Cause: status.CauseSetup}
	for name, test := range map[string]struct {
		welcome, noTray bool
		reports         []status.Report
		// asked is the start of each dialog.
		asked []string
	}{
		"new device":   {welcome: true, reports: []status.Report{{State: status.Pending}, setup, setup}, asked: []string{"\nPaste"}},
		"no tray":      {welcome: true, noTray: true, reports: []status.Report{setup}, asked: []string{"KeeRelay runs", "\nPaste"}},
		"linked":       {welcome: true, reports: []status.Report{{State: status.Synced}, setup}},
		"at the login": {noTray: true, reports: []status.Report{setup}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				world := newWorld(t)
				world.noTray, world.answers = test.noTray, []answer{cancel}
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				service := app.New(app.Config{
					Daemon: world, Screen: world, Dialogs: dialogs{world}, Desktop: world, Retry: time.Second,
					Log: func(string, error) {}, Now: time.Now, Welcome: test.welcome,
				})
				go service.Run(ctx)
				for _, report := range test.reports {
					world.send(report)
				}
				if !slices.EqualFunc(world.asked, test.asked, strings.HasPrefix) || world.windows != 0 {
					t.Errorf("dialogs %q", world.asked)
				}
			})
		})
	}
}

// TestVersions shows a daemon of another build in the diagnostics.
func TestVersions(t *testing.T) {
	now := time.Now()
	view := tray.View{Running: true, Version: "two"}
	for version, want := range map[string]string{"": "older.", "one": "one."} {
		if got := tray.FactsText(view.Facts(&status.Health{Version: version}, nil, now)); !strings.Contains(got, "Daemon version: "+want) {
			t.Errorf("diagnostics %q", got)
		}
	}
	if got := tray.FactsText(view.Facts(&status.Health{Version: "two"}, nil, now)); strings.Contains(got, "Daemon version") {
		t.Errorf("diagnostics %q", got)
	}
}

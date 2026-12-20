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

// home is the main daemon. It also manages the copies.
type home struct {
	*world
	copies []string
	opened map[string]*world
}

func (home *home) Copies(_ context.Context, add string) ([]string, error) {
	if add != "" {
		home.copies = append(home.copies, add)
		_ = home.call("add %s", add)
	}
	return slices.Clone(home.copies), nil
}

func (home *home) RemoveCopy(_ context.Context, name string) error {
	home.copies = slices.DeleteFunc(home.copies, func(item string) bool { return item == name })
	return home.call("remove %s", name)
}

func newWorld(t *testing.T) *world {
	return &world{t: t, events: make(chan event)}
}

// runGroup starts a tray client for all copies.
func runGroup(t *testing.T, test func(home *home, group *app.Group, screen *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		main := newWorld(t)
		main.health = status.Health{Database: "/home/ink/vault.kdbx", Server: "https://one"}
		main.enrolled = true
		home, screen := &home{world: main, opened: map[string]*world{}}, newWorld(t)
		ctx, stop := context.WithCancel(t.Context())
		group := app.NewGroup(app.GroupConfig{
			Config: app.Config{
				Screen: screen, Dialogs: dialogs{main}, Desktop: main, Retry: time.Second,
				Log: func(task string, err error) { t.Logf("%s: %v", task, err) },
				Now: func() time.Time { return time.Now().UTC() }, Quit: stop,
			},
			Home: home,
			Open: func(name string) app.Daemon {
				copied := newWorld(t)
				home.opened[name] = copied
				return copied
			},
		})
		done := make(chan struct{})
		go func() { defer close(done); group.Run(ctx) }()
		defer func() { stop(); <-done }()
		synctest.Wait()
		test(home, group, screen)
	})
}

// addUSB adds a copy on a drive with a conflict, and selects it.
func addUSB(t *testing.T, home *home, group *app.Group) *world {
	t.Helper()
	home.events <- event{report: status.Report{State: status.Synced}}
	synctest.Wait()
	home.answers = []answer{{yes: true}, {text: "/media/USB Drive/vault.kdbx"}, {code: code}}
	group.Click(context.Background(), tray.AddCopy)
	synctest.Wait()
	usb := home.opened["usb-drive"]
	if usb == nil || !slices.Equal(usb.calls, []string{"connect https://one /media/USB Drive/vault.kdbx"}) {
		t.Fatalf("copies %v, failures %v", home.opened, home.failures)
	}
	usb.events <- event{report: status.Report{State: status.Conflict, Conflicts: 1}}
	synctest.Wait()
	return usb
}

func TestGroup(t *testing.T) {
	runGroup(t, func(home *home, group *app.Group, screen *world) {
		home.events <- event{report: status.Report{State: status.Synced}}
		synctest.Wait()
		if !screen.menu.Items[0].Hidden || screen.menu.Icon != tray.IconSynced {
			t.Fatalf("one copy: %+v", screen.menu.Items[0])
		}
		addUSB(t, home, group)
		menu := screen.menu
		if menu.Items[0].Title != "ink: Synced" || menu.Items[1].Title != "usb-drive: Conflict" || !menu.Items[1].Checked ||
			menu.Icon != tray.IconConflict || len(home.notices) != 1 || !strings.HasPrefix(home.notices[0], "usb-drive: ") {
			t.Fatalf("menu %+v, notices %q", menu.Items[:2], home.notices)
		}
	})
}

func TestSelectCopy(t *testing.T) {
	runGroup(t, func(home *home, group *app.Group, _ *world) {
		ctx := context.Background()
		usb := addUSB(t, home, group)
		group.Click(ctx, tray.CopyAction(0))
		group.Click(ctx, tray.Sync)
		group.Click(ctx, tray.CopyAction(1))
		group.Click(ctx, tray.Sync)
		if !slices.Equal(home.calls, []string{"add usb-drive", "sync"}) || usb.calls[1] != "sync" {
			t.Fatalf("calls %q, %q", home.calls, usb.calls)
		}
	})
}

func TestRemoveCopies(t *testing.T) {
	runGroup(t, func(home *home, group *app.Group, screen *world) {
		ctx := context.Background()
		usb := addUSB(t, home, group)
		// A removal asks first.
		home.answers = []answer{cancel}
		group.Click(ctx, tray.RemoveCopy)
		usb.warning = "revoke it on the server"
		home.answers = []answer{{yes: true}}
		group.Click(ctx, tray.RemoveCopy)
		synctest.Wait()
		if !slices.Equal(usb.calls[1:], []string{"leave"}) || home.calls[len(home.calls)-1] != "remove usb-drive" ||
			!screen.menu.Items[1].Hidden || !slices.Contains(home.asked, "revoke it on the server") {
			t.Fatalf("calls %q, %q, asked %q", home.calls, usb.calls, home.asked)
		}
		// The main settings can also leave. They stay without a server.
		home.answers = []answer{{yes: true}}
		group.Click(ctx, tray.RemoveCopy)
		if home.calls[len(home.calls)-1] != "leave" || len(home.failures) != 0 {
			t.Fatalf("calls %q, failures %q", home.calls, home.failures)
		}
	})
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	app "github.com/403-html/keerelay/app/tray"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

const (
	retry = 2 * time.Second
	right = "right"
	// deviceToken connects a device, but it is not the admin token.
	deviceToken = "device"
)

// answer is what the user types or selects in one dialog.
type answer struct {
	text  string
	token string
	index int
	yes   bool
	err   error
}

var cancel = answer{err: tray.ErrCancelled}

// event is the next answer to Wait.
type event struct {
	report status.Report
	err    error
}

// world has fakes for all ports.
type world struct {
	t       *testing.T
	service *app.Service
	events  chan event
	health  status.Health
	// number is only for Wait.
	number uint64

	answers []answer
	// asked has the text of each dialog, calls has the commands.
	asked, calls, notices, failures []string
	menu                            tray.Menu
	locked                          bool
	login                           bool
	token                           string
	enrolled                        bool
	conflicts                       []merge.Comparison
	revisions                       []vault.Revision
}

func (world *world) call(format string, values ...any) error {
	world.calls = append(world.calls, fmt.Sprintf(format, values...))
	return nil
}

func (world *world) next(text string) answer {
	world.asked = append(world.asked, text)
	if len(world.answers) == 0 {
		world.t.Fatalf("there is no answer for %q", text)
	}
	answer := world.answers[0]
	world.answers = world.answers[1:]
	return answer
}

func (world *world) Wait(ctx context.Context, after uint64) (status.Report, uint64, error) {
	if after != world.number {
		world.t.Errorf("wait after %d, want %d", after, world.number)
	}
	select {
	case <-ctx.Done():
		return status.Report{}, 0, ctx.Err()
	case event := <-world.events:
		world.number++
		if event.err != nil {
			world.number = 0
		}
		return event.report, world.number, event.err
	}
}

func (world *world) Health(context.Context) (status.Health, error) {
	return world.health, nil
}
func (world *world) Sync(context.Context) error { return world.call("sync") }
func (world *world) Lock(context.Context) error { return world.call("lock") }

func (world *world) Pause(_ context.Context, paused bool) error {
	return world.call("pause %t", paused)
}

func (world *world) Unlock(_ context.Context, password string) error {
	if password != right {
		return replica.ErrCredentials
	}
	world.locked = false
	return world.call("unlock")
}

func (world *world) Conflicts(context.Context) ([]merge.Comparison, error) {
	if world.locked {
		return nil, replica.ErrLocked
	}
	return world.conflicts, nil
}

func (world *world) Resolve(_ context.Context, key string, choice merge.Choice) error {
	return world.call("resolve %s %s", key, choice)
}

func (world *world) Revisions(context.Context) ([]vault.Revision, error) { return world.revisions, nil }

func (world *world) Restore(_ context.Context, number uint64, digest string) error {
	if world.locked {
		return replica.ErrLocked
	}
	return world.call("restore %d %s", number, digest)
}

func (world *world) Devices(_ context.Context, server, token string) ([]vault.Device, error) {
	if server != world.health.Server {
		return nil, replica.ErrOtherServer
	}
	if token != world.token {
		return nil, vault.ErrUnauthorized
	}
	return []vault.Device{{DeviceID: "aa", Name: "laptop"}, {DeviceID: "bb", Name: "phone"}}, nil
}

func (world *world) Revoke(_ context.Context, server, token, device string) error {
	return world.call("revoke %s %s %s", server, token, device)
}

func (world *world) Connect(_ context.Context, server, database, token string) error {
	if !world.enrolled || world.health.Server != server {
		if token == "" {
			return replica.ErrNoToken
		}
		if token != world.token && token != deviceToken {
			return vault.ErrUnauthorized
		}
	}
	world.enrolled, world.health.Server = true, server
	return world.call("connect %s %s", server, database)
}

func (world *world) Show(menu tray.Menu) { world.menu = menu }

func (world *world) Ask(_ context.Context, question tray.Question) (bool, error) {
	answer := world.next(question.Text)
	return answer.yes, answer.err
}

// dialogs has the methods of the Dialogs port.
type dialogs struct{ *world }

func (dialogs dialogs) Connect(_ context.Context, _, text string) (tray.Connection, error) {
	answer := dialogs.next(text)
	return tray.Connection{Server: answer.text, Token: answer.token}, answer.err
}

func (dialogs dialogs) Secret(_ context.Context, _, text string) (string, error) {
	answer := dialogs.next(text)
	return answer.text, answer.err
}

func (dialogs dialogs) File(_ context.Context, _ string, create bool) (string, error) {
	answer := dialogs.next(fmt.Sprintf("file, create %t", create))
	return answer.text, answer.err
}

func (dialogs dialogs) Pick(_ context.Context, list tray.List) (int, error) {
	answer := dialogs.next(strings.Join(list.Rows, "\n"))
	return answer.index, answer.err
}

func (dialogs dialogs) Show(_ context.Context, _, text string) error {
	dialogs.asked = append(dialogs.asked, text)
	return nil
}

func (dialogs dialogs) Fail(_ context.Context, text string) error {
	dialogs.failures = append(dialogs.failures, text)
	return nil
}

func (world *world) Open(path string) error      { return world.call("open %s", path) }
func (world *world) Start(context.Context) error { return world.call("start") }
func (world *world) Logins() (bool, bool, bool)  { return world.login, !world.login, true }

func (world *world) Notify(text string) error {
	world.notices = append(world.notices, text)
	return nil
}

func (world *world) SetDaemonLogin(_ context.Context, login bool) error {
	world.login = login
	return world.call("daemon login %t", login)
}

func (world *world) SetTrayLogin(login bool) error { return world.call("tray login %t", login) }

// run starts a tray client in the fake time of synctest.
func run(t *testing.T, test func(t *testing.T, world *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		world := &world{
			t: t, events: make(chan event), token: "admin",
			health: status.Health{Database: "/vault.kdbx", ConfigFile: "/config.yaml", Server: "https://one", DeviceID: "aa"},
		}
		ctx, stop := context.WithCancel(t.Context())
		world.service = app.New(app.Config{
			Daemon: world, Screen: world, Dialogs: dialogs{world}, Desktop: world, Retry: retry,
			Log: func(task string, err error) { t.Logf("%s: %v", task, err) },
			Now: func() time.Time { return time.Now().UTC() }, Quit: stop,
		})
		done := make(chan struct{})
		go func() { defer close(done); world.service.Run(ctx) }()
		defer func() { stop(); <-done }()
		test(t, world)
	})
}

func (world *world) send(report status.Report) {
	world.events <- event{report: report}
	synctest.Wait()
}

func (world *world) lose(err error) {
	world.events <- event{err: err}
	synctest.Wait()
}

// click checks the commands of one click and that there is no error.
func (world *world) click(action tray.Action, answers []answer, want ...string) {
	world.t.Helper()
	world.calls, world.asked, world.answers = nil, nil, answers
	world.service.Click(context.Background(), action)
	if !slices.Equal(world.calls, want) || len(world.answers) != 0 || len(world.failures) != 0 {
		world.t.Errorf("%s: calls %q, want %q. Unused answers %v, failures %q",
			action, world.calls, want, world.answers, world.failures)
	}
}

func TestRoutineIsSilent(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		for _, state := range []status.State{
			status.Synced, status.Pending, status.Synchronizing, status.Synced, status.Offline, status.Synced,
		} {
			world.send(status.Report{State: state, Failing: time.Now()})
		}
		if len(world.notices) != 0 || world.menu.Icon != tray.IconSynced {
			t.Errorf("notices %q, icon %s", world.notices, world.menu.Icon)
		}
		world.send(status.Report{State: status.Conflict, Conflicts: 1})
		world.send(status.Report{State: status.Conflict, Conflicts: 1, Revision: 2})
		if !slices.Equal(world.notices, []string{tray.NoticeText(status.NoticeConflict)}) {
			t.Errorf("notices %q", world.notices)
		}
	})
}

func TestDaemonGoesAndComesBack(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.send(status.Report{State: status.Synced})
		world.lose(status.ErrNotRunning)
		if world.menu.Icon != tray.IconStopped {
			t.Fatalf("icon %s", world.menu.Icon)
		}
		world.click(tray.Fix, nil, "start")
		start := time.Now()
		world.lose(errors.New("another version"))
		if time.Since(start) != retry {
			t.Errorf("the next look came after %s", time.Since(start))
		}
		if world.menu.Icon != tray.IconError {
			t.Errorf("icon %s", world.menu.Icon)
		}
		world.send(status.Report{State: status.Synced})
		if world.menu.Icon != tray.IconSynced {
			t.Errorf("icon %s", world.menu.Icon)
		}
	})
}

func TestSimpleActions(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.send(status.Report{State: status.Synced})
		world.click(tray.Fix, nil)
		world.click(tray.Sync, nil, "sync")
		world.click(tray.Pause, nil, "pause true")
		world.send(status.Report{State: status.Paused, Paused: true})
		world.click(tray.Pause, nil, "pause false")
		world.click(tray.Open, nil, "open /vault.kdbx")
		world.click(tray.ConfigFile, nil, "open /config.yaml")
		world.click(tray.Lock, nil, "lock")
		world.click(tray.DaemonLogin, nil, "daemon login true")
		world.click(tray.DaemonLogin, nil, "daemon login false")
		world.click(tray.TrayLogin, nil, "tray login false")
		world.click(tray.Diagnostics, nil)
		if len(world.asked) != 1 || !strings.Contains(world.asked[0], "https://one") {
			t.Errorf("diagnostics %q", world.asked)
		}
		world.click(tray.Quit, nil)
	})
}

func TestReview(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.locked = true
		for _, key := range []string{"k1", "k2", "k3"} {
			world.conflicts = append(world.conflicts, merge.Comparison{
				Conflict: merge.Conflict{UUID: key}, Local: merge.Version{Exists: true, Name: key},
			})
		}
		world.send(status.Report{State: status.Conflict, Conflicts: 3})
		world.click(tray.Fix, []answer{{text: "wrong"}, {text: right}, {yes: true}, {}, cancel},
			"unlock", "resolve k1 local", "resolve k2 remote")
		if !strings.Contains(world.asked[1], "wrong") || !strings.Contains(world.asked[2], "k1") {
			t.Errorf("dialogs %q", world.asked)
		}
	})
}

func TestUnlock(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.send(status.Report{State: status.Locked})
		world.click(tray.Fix, []answer{cancel})
		world.click(tray.Fix, []answer{{text: right}}, "unlock")
	})
}

// TestWorkDuringAPause completes a sync that the user started.
func TestWorkDuringAPause(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.send(status.Report{State: status.Paused, Paused: true, Cause: status.CauseLocked})
		world.click(tray.Sync, nil, "sync")
		world.click(tray.Fix, []answer{{text: right}}, "unlock", "sync")
		world.conflicts = []merge.Comparison{{Conflict: merge.Conflict{UUID: "k1"}}}
		world.send(status.Report{State: status.Paused, Paused: true, Conflicts: 1})
		world.click(tray.Fix, []answer{cancel})
		world.click(tray.Fix, []answer{{yes: true}}, "resolve k1 local", "sync")
	})
}

func TestHistory(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.revisions = []vault.Revision{{Number: 1, SHA256: "one"}}
		world.click(tray.History, nil)
		if !strings.Contains(world.asked[0], "no older revision") {
			t.Errorf("dialogs %q", world.asked)
		}
		world.revisions = append(world.revisions, vault.Revision{Number: 2}, vault.Revision{Number: 3})
		world.click(tray.History, []answer{cancel})
		world.click(tray.History, []answer{{index: 1}, cancel})
		if len(world.notices) != 0 {
			t.Errorf("notices %q", world.notices)
		}
		world.locked = true
		world.click(tray.History, []answer{{index: 1}, {yes: true}, {text: right}}, "unlock", "restore 1 one")
		if !slices.Equal(world.notices, []string{tray.NoticeText(status.NoticeRestored)}) {
			t.Errorf("notices %q", world.notices)
		}
	})
}

func TestAcceptARestoredRevision(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.revisions = []vault.Revision{{Number: 1}, {Number: 2, SHA256: "two"}}
		world.send(status.Report{State: status.Error, Cause: status.CauseRestored})
		world.click(tray.Fix, []answer{cancel})
		world.click(tray.Fix, []answer{{yes: true}}, "restore 2 two")
	})
}

func TestDevices(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.answers = []answer{{text: "wrong"}}
		world.service.Click(context.Background(), tray.Devices)
		if !slices.Equal(world.failures, []string{vault.ErrUnauthorized.Error()}) {
			t.Errorf("failures %q", world.failures)
		}
		world.failures = nil
		world.click(tray.Devices, []answer{{text: "admin"}, {index: 1}, cancel})
		// The client knows the token now.
		world.click(tray.Devices, []answer{{index: 1}, {yes: true}}, "revoke https://one admin bb")
		world.click(tray.Lock, nil, "lock")
		world.click(tray.Devices, []answer{{text: "admin"}, cancel})
		// Another server must not get the token.
		world.health.Server = "https://evil"
		world.click(tray.Devices, []answer{cancel})
	})
}

func TestConnect(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.click(tray.Server, []answer{{text: " https://two/ "}, {token: "wrong"}, {token: "admin"}}, "connect https://two ")
		if !strings.Contains(world.asked[1], "needs a token") || !strings.Contains(world.asked[2], "does not accept") {
			t.Errorf("dialogs %q", world.asked)
		}
		// The same form had the admin token.
		world.click(tray.Devices, []answer{cancel})
		// An empty form only checks the connection.
		world.click(tray.Server, []answer{{}}, "connect https://two ")
		world.click(tray.Server, []answer{{token: "wrong"}, cancel}, "connect https://two ")
		// A device token connects, but it cannot show the devices.
		world.click(tray.Server, []answer{{text: "https://three", token: deviceToken}}, "connect https://three ")
		world.click(tray.Devices, []answer{cancel})
	})
}

func TestSetUp(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.health = status.Health{}
		world.send(status.Report{State: status.Error, Cause: status.CauseSetup})
		// The second form does not ask for the database again.
		world.click(tray.Fix, []answer{{text: "https://one"}, {yes: true}, {text: "/a.kdbx"}, {token: "admin"}},
			"connect https://one /a.kdbx")
	})
}

// TestOneDialog checks that a second flow does not open more dialogs.
func TestOneDialog(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.revisions = []vault.Revision{{Number: 1}, {Number: 2}}
		open := make(chan struct{})
		service := app.New(app.Config{
			Daemon: world, Screen: world, Desktop: world, Now: time.Now, Dialogs: slowDialogs{dialogs{world}, open},
		})
		go service.Click(t.Context(), tray.History)
		synctest.Wait()
		service.Click(t.Context(), tray.History)
		service.Click(t.Context(), tray.Sync)
		close(open)
		synctest.Wait()
		if len(world.asked) != 1 || !slices.Equal(world.calls, []string{"sync"}) {
			t.Errorf("dialogs %q, calls %q", world.asked, world.calls)
		}
	})
}

// slowDialogs wait for the user.
type slowDialogs struct {
	dialogs
	open chan struct{}
}

func (slow slowDialogs) Pick(_ context.Context, list tray.List) (int, error) {
	slow.asked = append(slow.asked, list.Title)
	<-slow.open
	return 0, tray.ErrCancelled
}

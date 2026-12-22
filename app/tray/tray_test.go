// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray_test

import (
	"cmp"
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
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

const (
	retry = 2 * time.Second
	right = "right"
	// code connects a device.
	code = "123-456"
)

// answer is what the user types or selects in one dialog.
type answer struct {
	text  string
	code  string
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
	enrolled                        bool
	conflicts                       []merge.Comparison
	revisions                       []vault.Revision
	// warning is the answer of Leave.
	warning string
	// untrusted needs a CA file for Connect. hash is the hash of a
	// certificate that the system does not trust.
	untrusted bool
	hash      string
	// windows is the number of open windows of Begin. shown has it for
	// each failure.
	windows int
	shown   []int
	// badFiles are the errors of Connect for a database.
	badFiles map[string]error
	// broken is the error of Revisions.
	broken error
	// syncFails is the error of Sync. during has the icon during Sync.
	syncFails error
	during    tray.Icon
	// noTray is a desktop without tray icons.
	noTray bool
}

func (world *world) Leave(context.Context) (string, error) {
	world.enrolled = false
	return world.warning, world.call("leave")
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
func (world *world) Sync(context.Context) error {
	world.during = world.menu.Icon
	return errors.Join(world.call("sync"), world.syncFails)
}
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

func (world *world) Revisions(context.Context) ([]vault.Revision, error) {
	return world.revisions, world.broken
}

func (world *world) Restore(_ context.Context, number uint64, digest string) error {
	if world.locked {
		return replica.ErrLocked
	}
	return world.call("restore %d %s", number, digest)
}

func (world *world) Others(context.Context) (int, error) {
	if !world.enrolled {
		return 0, vault.ErrUnauthorized
	}
	return 2, nil
}

func (world *world) Connect(_ context.Context, link setup.Link) error {
	server, database, typed := link.Server, link.Database, link.Code
	if err := world.trusts(link); err != nil {
		return err
	}
	if !world.enrolled || world.health.Server != server {
		if typed == "" {
			return replica.ErrNoToken
		}
		if _, ok := vault.ParseCode(typed); !ok {
			return vault.ErrNotACode
		}
		if typed != code {
			return vault.ErrUnauthorized
		}
	}
	world.enrolled, world.health.Server = true, server
	if err := world.badFiles[cmp.Or(database, world.health.Database)]; err != nil {
		return err
	}
	return world.call("connect %s %s", server, database)
}

// trusts checks the certificate as the daemon does.
func (world *world) trusts(link setup.Link) error {
	switch {
	case link.CAFile != "":
		return nil
	case world.untrusted:
		return replica.ErrCertificate
	case world.hash == "" || setup.Same(link.Hash, world.hash):
		return nil
	case link.Hash != "":
		return setup.ErrMismatch
	}
	return setup.Untrusted{Hash: world.hash}
}

func (world *world) Show(menu tray.Menu) { world.menu = menu }

func (world *world) Ask(_ context.Context, question tray.Question) (bool, error) {
	answer := world.next(question.Text)
	return answer.yes, answer.err
}

// dialogs has the methods of the Dialogs port.
type dialogs struct{ *world }

// Begin counts the windows that are open.
func (dialogs dialogs) Begin(ctx context.Context) (context.Context, func()) {
	dialogs.windows++
	return ctx, func() { dialogs.windows-- }
}

func (dialogs dialogs) Connect(_ context.Context, prompt tray.Prompt) (tray.Connection, error) {
	answer := dialogs.next(prompt.Problem + "\n" + prompt.Text)
	return tray.Connection{Server: answer.text, Code: answer.code}, answer.err
}

func (dialogs dialogs) Secret(_ context.Context, prompt tray.Prompt) (string, error) {
	answer := dialogs.next(prompt.Problem + "\n" + prompt.Text)
	return answer.text, answer.err
}

func (dialogs dialogs) Choose(_ context.Context, conflict tray.Conflict) (bool, error) {
	answer := dialogs.next(conflict.Title + "\n" + conflict.Text())
	return answer.yes, answer.err
}

func (dialogs dialogs) Facts(_ context.Context, _ string, facts []tray.Fact) error {
	dialogs.asked = append(dialogs.asked, tray.FactsText(facts))
	return nil
}

func (dialogs dialogs) File(_ context.Context, _ string, create bool) (string, error) {
	answer := dialogs.next(fmt.Sprintf("file, create %t", create))
	return answer.text, answer.err
}

func (dialogs dialogs) Pick(_ context.Context, list tray.List) (int, error) {
	var rows []string
	for _, row := range list.Rows {
		rows = append(rows, row.Title)
	}
	answer := dialogs.next(strings.Join(rows, "\n"))
	return answer.index, answer.err
}

func (dialogs dialogs) Show(_ context.Context, _, text string) error {
	dialogs.asked = append(dialogs.asked, text)
	return nil
}

func (dialogs dialogs) Fail(_ context.Context, text string) error {
	dialogs.failures = append(dialogs.failures, text)
	dialogs.shown = append(dialogs.shown, dialogs.windows)
	return nil
}

func (world *world) Open(path string) error      { return world.call("open %s", path) }
func (world *world) Start(context.Context) error { return world.call("start") }
func (world *world) ShowsTray() bool             { return !world.noTray }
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
			t: t, events: make(chan event),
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
	if !slices.Equal(world.calls, want) || len(world.answers) != 0 || len(world.failures) != 0 || world.windows != 0 {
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
		if len(world.asked) != 1 || !strings.Contains(world.asked[0], "https://one") || strings.Contains(world.asked[0], "Other devices") {
			t.Errorf("diagnostics %q", world.asked)
		}
		world.enrolled = true
		world.click(tray.Diagnostics, nil)
		if !strings.Contains(world.asked[0], "Other devices: 2") {
			t.Errorf("diagnostics of a connected device %q", world.asked)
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

func TestConnect(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.click(tray.Server, []answer{{text: " https://two/ "}, {code: "token"}, {code: "999-999"}, {code: code}}, "connect https://two ")
		if !strings.Contains(world.asked[1], "needs a code") || !strings.Contains(world.asked[2], "not a code") ||
			!strings.Contains(world.asked[3], "does not accept") {
			t.Errorf("dialogs %q", world.asked)
		}
		// An empty form only checks the connection.
		world.click(tray.Server, []answer{{}}, "connect https://two ")
		// A connected device does not send the code.
		world.click(tray.Server, []answer{{code: "wrong"}}, "connect https://two ")
	})
}

func TestSetUp(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.health = status.Health{}
		world.send(status.Report{State: status.Error, Cause: status.CauseSetup})
		// The server is empty, so there is no question about a download.
		world.click(tray.Fix, []answer{{text: "https://one"}, {code: code}, {yes: true}, {text: "/a.kdbx"}, {yes: true}},
			"connect https://one ", "connect https://one /a.kdbx", "daemon login true", "tray login true")
		if !strings.Contains(world.asked[2], "no database yet") || world.asked[3] != "file, create false" {
			t.Errorf("dialogs %q", world.asked)
		}
	})
}

// TestSetUpAnotherDevice downloads the database of the server.
func TestSetUpAnotherDevice(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.health = status.Health{}
		world.revisions = []vault.Revision{{Number: 1}}
		world.send(status.Report{State: status.Error, Cause: status.CauseSetup})
		world.click(tray.Fix, []answer{{text: "https://one", code: code}, {yes: true}, {text: "/a.kdbx"}, cancel},
			"connect https://one ", "connect https://one /a.kdbx")
		if !strings.Contains(world.asked[1], "already has your database") || world.asked[2] != "file, create true" {
			t.Errorf("dialogs %q", world.asked)
		}
	})
}

// TestSetUpWithAWrongFile asks for the database again, also if an older
// version saved the wrong path.
func TestSetUpWithAWrongFile(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.revisions = []vault.Revision{{Number: 1}}
		world.badFiles = map[string]error{"/other.kdbx": replica.ErrNoAncestor, "/text": replica.ErrCorrupt}
		world.health = status.Health{Database: "/other.kdbx"}
		world.send(status.Report{State: status.Error, Cause: status.CauseSetup})
		world.click(tray.Fix, []answer{
			{text: "https://one", code: code}, {}, {text: "/text"}, {yes: true}, {text: "/a.kdbx"}, cancel,
		}, "connect https://one /a.kdbx")
		if !strings.Contains(world.asked[1], "not a copy of the database") || !strings.Contains(world.asked[3], "not a complete") {
			t.Errorf("dialogs %q", world.asked)
		}
		// The download is damaged, so another path does not help.
		world.answers = []answer{{}, {yes: true}, {text: "/text"}}
		world.service.Click(t.Context(), tray.Fix)
		if len(world.failures) != 1 || len(world.answers) != 0 {
			t.Errorf("failures %q, unused %v", world.failures, world.answers)
		}
	})
}

// TestLinkedDeviceKeepsItsFile does not ask for a file if the device has one.
func TestLinkedDeviceKeepsItsFile(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.badFiles = map[string]error{"/vault.kdbx": replica.ErrNoAncestor}
		world.send(status.Report{State: status.Synced})
		world.answers = []answer{{text: "https://two", code: code}}
		world.service.Click(t.Context(), tray.Server)
		if len(world.failures) != 1 || len(world.asked) != 1 {
			t.Errorf("failures %q, dialogs %q", world.failures, world.asked)
		}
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

// TestConnectWithACertificate asks for the file of a certificate that the
// system does not trust, and keeps the code for the next try.
func TestConnectWithACertificate(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.untrusted = true
		world.click(tray.Server, []answer{{text: "https://two", code: code}, cancel})
		world.click(tray.Server, []answer{{text: "https://two", code: code}, {text: "/cert.pem"}}, "connect https://two ")
		if !strings.Contains(world.asked[1], "file, create false") {
			t.Errorf("dialogs %q", world.asked)
		}
	})
}

// TestErrorInTheWindow shows the error of a task in the window of the task.
func TestErrorInTheWindow(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.broken = errors.New("no server")
		world.service.Click(t.Context(), tray.History)
		if !slices.Equal(world.failures, []string{"no server"}) || !slices.Equal(world.shown, []int{1}) || world.windows != 0 {
			t.Errorf("failures %q in windows %v, open %d", world.failures, world.shown, world.windows)
		}
	})
}

// TestSyncShowsAtOnce shows the sync from the click until the next report.
func TestSyncShowsAtOnce(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.send(status.Report{State: status.Synced})
		world.click(tray.Sync, nil, "sync")
		if world.during != tray.IconSyncing || world.menu.Icon != tray.IconSyncing {
			t.Errorf("icon %s during the call, %s after it", world.during, world.menu.Icon)
		}
		world.send(status.Report{State: status.Synced})
		if world.menu.Icon != tray.IconSynced {
			t.Errorf("icon %s after the report", world.menu.Icon)
		}
		world.syncFails = errors.New("no daemon")
		world.service.Click(t.Context(), tray.Sync)
		if world.menu.Icon != tray.IconSynced || len(world.failures) != 1 {
			t.Errorf("icon %s, failures %q", world.menu.Icon, world.failures)
		}
	})
}

// hash is the hash of the certificate of the test server.
const hash = "APLG-3UEI-GXA4-UPYS"

// TestSetupString connects with a setup string, without more questions.
func TestSetupString(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.hash = hash
		world.click(tray.Server, []answer{{text: " keerelay://two/" + code + "/" + hash}}, "connect https://two ")
	})
}

// TestCompareTheHash shows the hash of a certificate that the system does
// not trust. The user can also select its file.
func TestCompareTheHash(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.hash = hash
		world.click(tray.Server, []answer{{text: "https://two", code: code}, {yes: true}}, "connect https://two ")
		if !strings.Contains(world.asked[1], hash) {
			t.Errorf("dialogs %q", world.asked)
		}
		world.enrolled = false
		world.click(tray.Server, []answer{{text: "https://three", code: code}, {}, {text: "/cert.pem"}}, "connect https://three ")
		world.click(tray.Server, []answer{{text: "https://four", code: code}, cancel})
	})
}

// TestOtherCertificate stops if the server has another certificate than
// the setup string.
func TestOtherCertificate(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.hash = hash
		world.answers = []answer{{text: "keerelay://two/" + code + "/AAAA-AAAA-AAAA-AAAA"}}
		world.service.Click(t.Context(), tray.Server)
		if len(world.calls) != 0 || len(world.failures) != 1 || !strings.Contains(world.failures[0], "does not match") {
			t.Errorf("calls %q, failures %q", world.calls, world.failures)
		}
	})
}

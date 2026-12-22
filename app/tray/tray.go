// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package tray has the use cases of the system tray client. It shows the
// status of the daemon and sends the commands of the user to it. It never
// does a sync.
package tray

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

// Daemon is the port for the local connection to the daemon.
type Daemon interface {
	// Wait returns the report and its number when the number is not after.
	// It returns status.ErrNotRunning if there is no daemon.
	Wait(ctx context.Context, after uint64) (status.Report, uint64, error)
	Health(ctx context.Context) (status.Health, error)
	// Sync starts one sync, also during a pause.
	Sync(ctx context.Context) error
	Pause(ctx context.Context, paused bool) error
	Unlock(ctx context.Context, password string) error
	Lock(ctx context.Context) error
	// Conflicts returns the conflicts without a choice. It returns
	// replica.ErrLocked if the daemon has no password.
	Conflicts(ctx context.Context) ([]merge.Comparison, error)
	Resolve(ctx context.Context, key string, choice merge.Choice) error
	Revisions(ctx context.Context) ([]vault.Revision, error)
	// Restore fails if the revision does not have the digest.
	Restore(ctx context.Context, number uint64, digest string) error
	// Others returns the number of other active devices on the server.
	Others(ctx context.Context) (int, error)
	// Connect returns replica.ErrNoToken if it needs a code. It returns a
	// setup.Untrusted if the system does not trust the certificate, and
	// setup.ErrMismatch if the certificate does not have the hash.
	Connect(ctx context.Context, link setup.Link) error
	// Leave revokes the copy on the server and forgets it. The warning
	// tells if the server did not revoke it.
	Leave(ctx context.Context) (string, error)
}

// Screen is the port for the icon and the menu.
type Screen interface{ Show(menu tray.Menu) }

// Dialogs is the port for the questions. Each one returns
// tray.ErrCancelled if the user closes the dialog.
type Dialogs interface {
	// Begin returns a context for the dialogs of one task. They use one
	// window until end.
	Begin(ctx context.Context) (context.Context, func())
	// Ask returns true for the first answer.
	Ask(ctx context.Context, question tray.Question) (bool, error)
	// Connect asks for the server address and a token in one form.
	Connect(ctx context.Context, prompt tray.Prompt) (tray.Connection, error)
	Secret(ctx context.Context, prompt tray.Prompt) (string, error)
	// File returns a path. With create, the file does not exist yet.
	File(ctx context.Context, title string, create bool) (string, error)
	// Pick returns the index of a row.
	Pick(ctx context.Context, list tray.List) (int, error)
	// Choose shows a conflict. It returns true to keep this device.
	Choose(ctx context.Context, conflict tray.Conflict) (bool, error)
	Show(ctx context.Context, title, text string) error
	// Facts shows values that the user can copy.
	Facts(ctx context.Context, title string, facts []tray.Fact) error
	Fail(ctx context.Context, text string) error
}

// Desktop is the port for the other programs of the desktop.
type Desktop interface {
	// Open opens a file with its default program.
	Open(path string) error
	Notify(text string) error
	// ShowsTray reports if the desktop shows tray icons.
	ShowsTray() bool
	// Start starts the daemon.
	Start(ctx context.Context) error
	// Logins tells if the daemon and the tray client start at login.
	// supported is false if the daemon cannot do this here.
	Logins() (daemon, tray, supported bool)
	SetDaemonLogin(ctx context.Context, login bool) error
	SetTrayLogin(login bool) error
}

// Config has the ports of the tray client.
type Config struct {
	Daemon  Daemon
	Screen  Screen
	Dialogs Dialogs
	Desktop Desktop
	// Log gets the problems that the user does not see.
	Log func(task string, err error)
	// Now is the clock in the time zone of the user.
	Now func() time.Time
	// Retry is the time between two looks for the daemon.
	Retry time.Duration
	// Version is the build of this program.
	Version string
	// Welcome is true if the user started the program. Then a new device
	// opens the setup, because the user can miss the icon.
	Welcome bool
	// Quit ends the program.
	Quit func()
}

// Service is the tray client.
type Service struct {
	config  Config
	notices status.Notices
	// dialog lets the user do only one thing with dialogs at a time.
	dialog *sync.Mutex

	// The lock protects the fields below.
	lock sync.Mutex
	view tray.View
	// sent is true when the daemon got the sync of a click. Its next
	// report shows the sync, so it ends view.Starting.
	sent bool
	// ready gets one value at the first report of a complete start. It
	// is true if the device needs the setup.
	ready chan bool
}

// New returns a tray client.
func New(config Config) *Service {
	return &Service{
		config: config, dialog: &sync.Mutex{}, ready: make(chan bool, 1), view: tray.View{Version: config.Version},
	}
}

// Run shows the status until the context ends.
func (service *Service) Run(ctx context.Context) {
	service.refreshLogins()
	if service.config.Welcome {
		go service.welcome(ctx)
	}
	var number uint64
	for ctx.Err() == nil {
		report, next, err := service.config.Daemon.Wait(ctx, number)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			number = 0
			service.lost(err)
			pause(ctx, service.config.Retry)
			continue
		}
		if number == 0 {
			service.refreshHealth(ctx)
		}
		number = next
		service.received(report)
	}
}

// lost shows that there is no daemon, or another version of it.
func (service *Service) lost(err error) {
	service.update(func(view *tray.View) {
		view.Running, view.Problem, view.Report, view.Starting = false, "", status.Report{}, false
		service.sent = false
		if !errors.Is(err, status.ErrNotRunning) {
			view.Problem = err.Error()
		}
	})
}

func (service *Service) received(report status.Report) {
	service.update(func(view *tray.View) {
		view.Running, view.Problem, view.Report = true, "", report
		if service.sent {
			view.Starting, service.sent = false, false
		}
	})
	service.started(report)
	if notice := service.notices.Next(report, service.config.Now()); notice != "" {
		service.notify(notice)
	}
}

func (service *Service) notify(notice status.Notice) {
	if err := service.config.Desktop.Notify(tray.NoticeText(notice)); err != nil {
		service.config.Log("notification", err)
	}
}

// refreshHealth keeps the path of the database, also for the time after
// the daemon stopped.
func (service *Service) refreshHealth(ctx context.Context) {
	health, err := service.config.Daemon.Health(ctx)
	if err != nil {
		service.config.Log("health", err)
		return
	}
	service.update(func(view *tray.View) { view.Database = health.Database })
}

func (service *Service) refreshLogins() {
	daemon, login, supported := service.config.Desktop.Logins()
	service.update(func(view *tray.View) {
		view.DaemonLogin, view.TrayLogin, view.LoginHidden = daemon, login, !supported
	})
}

// update changes the view and shows it. The lock also keeps the menus in
// their order.
func (service *Service) update(change func(*tray.View)) {
	service.lock.Lock()
	defer service.lock.Unlock()
	change(&service.view)
	service.config.Screen.Show(service.view.Menu(service.config.Now()))
}

func (service *Service) current() tray.View {
	service.lock.Lock()
	defer service.lock.Unlock()
	return service.view
}

func pause(ctx context.Context, delay time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}

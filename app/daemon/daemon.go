// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package daemon keeps the local database and the vault in sync without
// the user. It decides when to sync. The package client does the sync.
package daemon

import (
	"context"
	"sync"
	"time"

	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/status"
)

// Vault is the port for the linked database and its server. Each call
// uses the current settings, so a change of them needs no restart.
type Vault interface {
	// Stamp changes when a program writes the database. It is empty if
	// the file is missing. The error tells that the settings have no file.
	Stamp() (string, error)
	// InSync compares the digest of the file with the last sync. It also
	// compares the revision number, if it is not 0.
	InSync(number uint64) bool
	// Sync does one sync. It returns replica.ErrLocked if it needs a
	// password, and replica.ErrSyncing if another process does a sync.
	Sync(ctx context.Context) (client.Result, error)
	// Watch calls notify with 0 when the event stream is open, and with
	// the number of each new revision. It returns when the stream ends.
	Watch(ctx context.Context, notify func(number uint64)) error
	// Unlock checks the master password and keeps it in memory.
	Unlock(ctx context.Context, password string) error
	// Lock forgets the master password.
	Lock()
}

// Records is the port for the report. It stays there after a restart.
type Records interface {
	// LoadReport returns an empty report if there is none.
	LoadReport() (status.Report, error)
	SaveReport(report status.Report) error
}

// Log is the port for the log of the daemon.
type Log interface {
	// Changed records a new state, and the first state after a start.
	Changed(report status.Report)
	// Completed records a sync that did something.
	Completed(result client.Result)
	Failed(task string, err error)
}

// Config has the ports and the times of the daemon.
type Config struct {
	Vault   Vault
	Records Records
	Log     Log
	// Now is the wall clock. It also runs while the device sleeps.
	Now func() time.Time
	// Tick is the time between two looks at the schedule.
	Tick time.Duration
	// Settle is how long the file must stay the same before a sync.
	Settle time.Duration
}

// Service is the daemon for one vault. Only Run starts a sync, so there
// is never more than one at a time.
type Service struct {
	config Config
	wake   chan struct{}

	// The lock protects the fields below. The fields above never change.
	lock   sync.Mutex
	report status.Report
	saved  status.Report
	hints  hints
	live   bool
	// number counts the changes of the report. changed closes at the next one.
	number  uint64
	changed chan struct{}
	// logged is true after the first complete state is in the log.
	logged bool

	// Only Run uses the fields below.
	settled string
	// manual is true if the user started the current attempt.
	manual   bool
	failures int
	tried    time.Time
	// looked is the time of the last answer to an event of the server.
	looked time.Time
	last   time.Time
}

// hints tell the daemon to look for changes.
type hints struct {
	// force starts a sync without a comparison.
	force bool
	// manual means that the user wants one sync, also during a pause.
	manual bool
	// local and remote start a sync only if there is a change.
	local  bool
	remote uint64
	// opened means that a new event stream possibly missed events.
	opened bool
}

// New returns a daemon. It continues a pause from before a restart.
func New(config Config) (*Service, error) {
	report, err := config.Records.LoadReport()
	if err != nil {
		return nil, err
	}
	service := &Service{
		config: config, wake: make(chan struct{}, 1), report: report, saved: report,
		number: 1, changed: make(chan struct{}),
	}
	service.report.State = status.Pending
	service.hints.force = true
	return service, nil
}

// Report returns the current status.
func (service *Service) Report() status.Report {
	service.lock.Lock()
	defer service.lock.Unlock()
	return service.report.Visible()
}

// Wait returns the status and its number. If the number is still after, it
// first waits for a change or for the end of the context.
func (service *Service) Wait(ctx context.Context, after uint64) (status.Report, uint64) {
	service.lock.Lock()
	number, changed := service.number, service.changed
	service.lock.Unlock()
	if number == after {
		select {
		case <-ctx.Done():
		case <-changed:
		}
	}
	service.lock.Lock()
	defer service.lock.Unlock()
	return service.report.Visible(), service.number
}

// Live reports if the event stream of the server is open.
func (service *Service) Live() bool {
	service.lock.Lock()
	defer service.lock.Unlock()
	return service.live
}

// Sync starts a sync soon. It does nothing during a pause.
func (service *Service) Sync() {
	service.hint(func(hints *hints) { hints.force = true })
}

// SyncNow starts one sync soon, also during a pause.
func (service *Service) SyncNow() {
	service.hint(func(hints *hints) { hints.force, hints.manual = true, true })
}

// LocalChanged tells the daemon that the local file possibly changed.
func (service *Service) LocalChanged() {
	service.hint(func(hints *hints) { hints.local = true })
}

// Pause stops the automatic sync. A running sync becomes complete.
func (service *Service) Pause() error { return service.setPaused(true) }

// Resume starts the automatic sync again and looks for changes.
func (service *Service) Resume() error {
	defer service.Sync()
	return service.setPaused(false)
}

// Unlock keeps the master password in memory for merges.
func (service *Service) Unlock(ctx context.Context, password string) error {
	if err := service.config.Vault.Unlock(ctx, password); err != nil {
		return err
	}
	service.Sync()
	return nil
}

// Lock forgets the master password.
func (service *Service) Lock() { service.config.Vault.Lock() }

func (service *Service) hint(change func(*hints)) {
	service.lock.Lock()
	change(&service.hints)
	service.lock.Unlock()
	select {
	case service.wake <- struct{}{}:
	default:
		// The daemon wakes up anyway and then reads all hints.
	}
}

func (service *Service) setPaused(paused bool) error {
	return service.update(func(report *status.Report) { report.Paused = paused })
}

// update changes the report. It saves and logs the report only if there
// is something new. It also logs the first complete state after a start.
func (service *Service) update(change func(*status.Report)) error {
	service.lock.Lock()
	defer service.lock.Unlock()
	before := service.report
	change(&service.report)
	report := service.report
	if report != before {
		service.number++
		close(service.changed)
		service.changed = make(chan struct{})
	}
	short := report.State == status.Pending || report.State == status.Synchronizing
	if short {
		// After a restart, the last complete state is more useful.
		report.State, report.Message, report.Cause = service.saved.State, service.saved.Message, service.saved.Cause
	}
	same := report.Same(service.saved)
	if same && (short || service.logged) {
		return nil
	}
	service.config.Log.Changed(report.Visible())
	if !short {
		service.logged = true
	}
	if same {
		return nil
	}
	if err := service.config.Records.SaveReport(report); err != nil {
		return err
	}
	service.saved = report
	return nil
}

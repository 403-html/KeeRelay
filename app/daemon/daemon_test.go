// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package daemon_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/app/daemon"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
)

const (
	tick   = 5 * time.Second
	settle = 2 * time.Second
)

var errBroken = errors.New("broken")

// world is a daemon with a fake vault, in the fake time of synctest.
type world struct {
	t       *testing.T
	service *daemon.Service
	stop    func()

	lock     sync.Mutex
	stamps   []string
	inSync   bool
	asked    []uint64
	result   client.Result
	err      error
	duration time.Duration
	running  int
	syncs    []time.Time
	// counted is the number of syncs at the end of the last wait.
	counted int
	// streams gets the number of opened event streams.
	streams int
	stream  chan uint64
	closed  chan error
	opens   bool
	offset  time.Duration
	locked  bool
	passErr error

	report  status.Report
	loadErr error
	saveErr error
	saves   int
	changes []status.State
	done    []client.Result
	failed  []string
}

func newWorld(t *testing.T) *world {
	return &world{
		t: t, stamps: []string{"one"}, inSync: true, opens: true,
		result: client.Result{Base: replica.Synced{Revision: 1}},
		stream: make(chan uint64), closed: make(chan error),
	}
}

func (world *world) start() {
	world.t.Helper()
	service, err := daemon.New(daemon.Config{
		Vault: world, Records: world, Log: world, Now: world.now, Tick: tick, Settle: settle,
	})
	if err != nil {
		world.t.Fatal(err)
	}
	world.service = service
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()
	world.stop = func() { cancel(); <-done }
}

func (world *world) with(change func()) {
	world.lock.Lock()
	defer world.lock.Unlock()
	change()
}

func (world *world) now() time.Time {
	world.lock.Lock()
	defer world.lock.Unlock()
	return time.Now().Add(world.offset)
}

// unset is a stamp of settings without a database.
const unset = "unset"

// Stamp returns the stamps in their order, and then the last one again.
func (world *world) Stamp() (string, error) {
	world.lock.Lock()
	defer world.lock.Unlock()
	stamp := world.stamps[0]
	if len(world.stamps) > 1 {
		world.stamps = world.stamps[1:]
	}
	if stamp == unset {
		return "", replica.ErrNotConfigured
	}
	return stamp, nil
}

func (world *world) InSync(number uint64) bool {
	world.lock.Lock()
	defer world.lock.Unlock()
	world.asked = append(world.asked, number)
	return world.inSync
}

func (world *world) Sync(ctx context.Context) (client.Result, error) {
	world.with(func() {
		world.syncs = append(world.syncs, time.Now())
		world.running++
		if world.running > 1 {
			world.t.Error("two syncs at the same time")
		}
	})
	select {
	case <-ctx.Done():
	case <-time.After(world.duration):
	}
	world.lock.Lock()
	defer world.lock.Unlock()
	world.running--
	if ctx.Err() != nil {
		return client.Result{}, ctx.Err()
	}
	return world.result, world.err
}

func (world *world) Watch(ctx context.Context, notify func(uint64)) error {
	opens := false
	world.with(func() { world.streams++; opens = world.opens })
	if !opens {
		return errBroken
	}
	notify(0)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case number := <-world.stream:
			notify(number)
		case err := <-world.closed:
			return err
		}
	}
}

func (world *world) Unlock(context.Context, string) error { return world.passErr }
func (world *world) Lock()                                { world.locked = true }

func (world *world) LoadReport() (status.Report, error) { return world.report, world.loadErr }

func (world *world) SaveReport(report status.Report) error {
	world.lock.Lock()
	defer world.lock.Unlock()
	world.saves++
	if world.saveErr == nil {
		world.report = report
	}
	return world.saveErr
}

func (world *world) Changed(report status.Report) {
	world.with(func() { world.changes = append(world.changes, report.State) })
}

func (world *world) Completed(result client.Result) {
	world.with(func() { world.done = append(world.done, result) })
}

func (world *world) Failed(task string, _ error) {
	world.with(func() { world.failed = append(world.failed, task) })
}

// wait advances the fake time and returns the number of syncs since the
// last wait. A hint can start a sync before wait is called. The lock lets
// a test read the fields of world without it, between two waits.
func (world *world) wait(delay time.Duration) int {
	world.with(func() {})
	time.Sleep(delay)
	synctest.Wait()
	before := world.counted
	world.counted = world.count()
	return world.counted - before
}

// send fails if there is no event stream that takes the value.
func send[value any](t *testing.T, stream chan value, item value) {
	t.Helper()
	select {
	case stream <- item:
	case <-time.After(time.Second):
		t.Fatal("there is no event stream")
	}
}

func (world *world) count() int {
	world.lock.Lock()
	defer world.lock.Unlock()
	return len(world.syncs)
}

func (world *world) want(state status.State) {
	world.t.Helper()
	if got := world.service.Report().State; got != state {
		world.t.Fatalf("state %s, want %s", got, state)
	}
}

func (world *world) wantSyncs(got, want int) {
	world.t.Helper()
	if got != want {
		world.t.Fatalf("%d syncs, want %d", got, want)
	}
}

func run(t *testing.T, test func(t *testing.T, world *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		world := newWorld(t)
		world.stop = func() {}
		defer func() { world.stop() }()
		test(t, world)
	})
}

// settled starts the daemon and waits until it is idle.
func (world *world) settled() {
	world.t.Helper()
	world.start()
	world.wait(tick)
	world.want(status.Synced)
}

func TestFirstSync(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.duration = time.Second
		world.start()
		synctest.Wait()
		world.want(status.Pending)
		world.wantSyncs(world.wait(settle), 1)
		world.want(status.Synchronizing)
		world.wait(time.Second)
		world.want(status.Synced)
		report := world.service.Report()
		if report.Revision != 1 || !report.Checked.Equal(time.Now()) || report.Message != "" {
			world.t.Errorf("report %+v", report)
		}
	})
}

func TestLocalChange(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		// The daemon wrote the file itself.
		world.service.LocalChanged()
		world.wantSyncs(world.wait(tick), 0)
		// A password manager writes for a few seconds. For a moment, there
		// is no file.
		world.with(func() { world.inSync, world.stamps = false, []string{"two", "", "", "three", "three"} })
		world.service.LocalChanged()
		world.wantSyncs(world.wait(4*settle-time.Millisecond), 0)
		world.want(status.Pending)
		world.wantSyncs(world.wait(time.Millisecond), 1)
		if !slices.Equal(world.asked, []uint64{0, 0}) {
			t.Errorf("compared with %v", world.asked)
		}
		// The file is stable now, so the next sync starts at once.
		world.service.Sync()
		world.wantSyncs(world.wait(0), 1)
	})
}

func TestFileThatNeverSettles(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.settled()
		world.stamps = nil
		for i := range 20 {
			world.stamps = append(world.stamps, string(rune('a'+i)))
		}
		world.service.Sync()
		world.wantSyncs(world.wait(15*settle-time.Millisecond), 0)
		world.want(status.Pending)
		world.wait(time.Millisecond)
		world.want(status.Waiting)
	})
}

func TestMissingFile(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.settled()
		world.with(func() { world.stamps, world.err = []string{""}, replica.ErrMissing })
		world.service.Sync()
		world.wantSyncs(world.wait(15*settle), 1)
		world.want(status.Away)
		// The daemon already knows that the file is missing.
		world.service.Sync()
		world.wantSyncs(world.wait(0), 1)
	})
}

func TestRemoteChange(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.wait(tick)
		send(t, world.stream, 1)
		world.wantSyncs(world.wait(0), 0)
		world.with(func() { world.inSync = false })
		send(t, world.stream, 2)
		// The last answer to an event was a moment ago.
		world.wantSyncs(world.wait(tick-time.Millisecond), 0)
		world.wantSyncs(world.wait(time.Millisecond), 1)
		if !slices.Equal(world.asked, []uint64{1, 2}) {
			t.Errorf("compared with %v", world.asked)
		}
	})
}

func TestSchedule(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.wantSyncs(world.wait(status.IdleDelay-tick), 0)
		world.wantSyncs(world.wait(2*tick), 1)
		// Without a stream, the daemon asks the server each minute.
		world.with(func() { world.opens = false })
		send(t, world.closed, errBroken)
		world.wait(tick)
		world.wait(time.Minute)
		world.wantSyncs(world.wait(10*time.Minute), 10)
	})
}

func TestReconnect(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.opens = false
		world.settled()
		// The delays are 5, 10, 20, 40 and then 60 seconds.
		world.wait(75*time.Second - tick)
		if world.streams != 5 {
			t.Errorf("%d streams, want 5", world.streams)
		}
		world.wait(2 * time.Minute)
		if world.streams != 7 {
			t.Errorf("%d streams, want 7", world.streams)
		}
		if !slices.Equal(world.failed, []string{"event stream"}) {
			t.Errorf("failures %v, want one", world.failed)
		}
		world.with(func() { world.opens = true })
		world.wait(2*time.Minute + time.Second)
		// Without a stream, the last sync is too old. So there is one sync
		// now, and one for the new stream.
		send(t, world.closed, errBroken)
		world.wantSyncs(world.wait(3*tick), 2)
		if len(world.failed) != 2 {
			t.Errorf("failures %v, want two", world.failed)
		}
	})
}

func TestOfflineAndBack(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.err = replica.ErrUnavailable })
		world.service.Sync()
		world.wait(0)
		world.want(status.Offline)
		report := world.service.Report()
		if report.Message != replica.ErrUnavailable.Error() || report.Revision != 1 {
			t.Errorf("report %+v", report)
		}
		// Three more syncs after 5, 10 and 20 seconds.
		world.wantSyncs(world.wait(35*time.Second), 3)
		// A change counts also if the digest was the same at the last sync.
		world.with(func() { world.err = nil })
		world.service.LocalChanged()
		world.wantSyncs(world.wait(0), 1)
		world.want(status.Synced)
		if got := world.service.Report().Message; got != "" {
			t.Errorf("message %q after a success", got)
		}
		// The delays start from the beginning.
		world.with(func() { world.err = replica.ErrUnavailable })
		world.service.Sync()
		world.wait(0)
		world.wantSyncs(world.wait(2*tick), 1)
	})
}

func TestSleepOfTheDevice(t *testing.T) {
	run(t, func(_ *testing.T, world *world) {
		world.settled()
		for _, offset := range []time.Duration{time.Minute, -time.Hour} {
			world.with(func() { world.offset = offset })
			world.wantSyncs(world.wait(tick), 1)
		}
		// A tick and 30 seconds is the limit. This is a slow computer.
		world.with(func() { world.offset += 30 * time.Second })
		world.wantSyncs(world.wait(tick), 0)
		world.with(func() { world.offset += 30*time.Second + time.Millisecond })
		world.wantSyncs(world.wait(tick), 1)
	})
}

func TestPause(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		if err := world.service.Pause(); err != nil {
			t.Fatal(err)
		}
		world.want(status.Paused)
		world.with(func() { world.inSync = false })
		world.service.LocalChanged()
		world.service.Sync()
		world.wantSyncs(world.wait(time.Hour), 0)
		world.stop()
		// The pause stays after a restart.
		world.start()
		world.wantSyncs(world.wait(time.Hour), 0)
		world.want(status.Paused)
		if err := world.service.Resume(); err != nil {
			t.Fatal(err)
		}
		world.wantSyncs(world.wait(settle), 1)
		world.want(status.Synced)
	})
}

func TestUnlock(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.err = replica.ErrLocked
		world.start()
		world.wait(tick)
		world.want(status.Locked)
		world.passErr = replica.ErrCredentials
		if err := world.service.Unlock(context.Background(), "wrong"); !errors.Is(err, replica.ErrCredentials) {
			t.Errorf("error %v", err)
		}
		world.wantSyncs(world.wait(time.Minute), 0)
		world.with(func() { world.passErr, world.err = nil, nil })
		if err := world.service.Unlock(context.Background(), "right"); err != nil {
			t.Error(err)
		}
		world.wantSyncs(world.wait(0), 1)
		world.want(status.Synced)
		world.service.Lock()
		if !world.locked {
			t.Error("the vault still has the password")
		}
	})
}

func TestConflict(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		conflict := &replica.Conflict{Items: []merge.Conflict{{UUID: "aa"}, {UUID: "bb"}}}
		world.result.Conflict = conflict
		world.start()
		world.wait(tick)
		world.want(status.Conflict)
		// A failure does not hide that there are conflicts.
		world.with(func() { world.err = replica.ErrUnavailable })
		world.service.Sync()
		world.wait(0)
		if report := world.service.Report(); report.Conflicts != 2 || report.State != status.Offline {
			t.Errorf("report %+v", report)
		}
	})
}

func TestStopDuringASync(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.duration = time.Hour })
		world.service.Sync()
		world.wait(time.Minute)
		world.want(status.Synchronizing)
		world.stop()
		if world.report.State != status.Synced || world.report.Message != "" {
			t.Errorf("saved report %+v, want the last complete state", world.report)
		}
		if len(world.failed) != 0 {
			t.Errorf("failures %v after a stop", world.failed)
		}
	})
}

func TestStopWhileTheFileChanges(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.stamps = []string{"two"} })
		world.service.Sync()
		world.wantSyncs(world.wait(settle/2), 0)
		world.stop()
		world.wantSyncs(world.count(), 1)
		if world.report.State != status.Synced {
			t.Errorf("saved report %+v", world.report)
		}
	})
}

func TestLogAndReport(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.service.Sync()
		world.wait(0)
		if world.saves != 1 || !slices.Equal(world.changes, []status.State{status.Synced}) {
			t.Errorf("%d saves and the states %v, want one", world.saves, world.changes)
		}
		if len(world.done) != 0 {
			t.Errorf("a sync without an operation is in the log")
		}
		for _, result := range []client.Result{
			{Operations: []replica.Operation{replica.Upload}}, {Dropped: true}, {AckError: errBroken},
		} {
			world.with(func() { world.result = result })
			world.service.Sync()
			world.wait(0)
		}
		if len(world.done) != 2 || !slices.Equal(world.failed, []string{"acknowledge"}) {
			t.Errorf("completed %v, failed %v", world.done, world.failed)
		}
	})
}

func TestLogAfterARestart(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.stop()
		world.changes = nil
		world.start()
		world.wait(tick)
		world.service.Sync()
		world.wait(0)
		if world.saves != 1 || !slices.Equal(world.changes, []status.State{status.Synced}) {
			t.Errorf("%d saves and the states %v, want one", world.saves, world.changes)
		}
	})
}

func TestBrokenReportFile(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.loadErr = errBroken
		if _, err := daemon.New(daemon.Config{Records: world}); !errors.Is(err, errBroken) {
			t.Errorf("error %v", err)
		}
		world.loadErr, world.saveErr = nil, errBroken
		world.start()
		world.wait(tick)
		world.want(status.Synced)
		if !slices.Equal(world.failed, []string{"status file"}) {
			t.Errorf("failures %v", world.failed)
		}
		if err := world.service.Pause(); !errors.Is(err, errBroken) {
			t.Errorf("error %v", err)
		}
	})
}

// TestEventStorm sends many events, like a hostile server.
func TestEventStorm(t *testing.T) {
	for _, test := range []struct {
		err  error
		want int
	}{
		// One sync each 5 seconds is the most.
		{nil, 12},
		// After 5, 10 and 20 seconds. The next one is after 75 seconds.
		{replica.ErrCorrupt, 3},
		{replica.ErrLocked, 0},
	} {
		run(t, func(t *testing.T, world *world) {
			world.settled()
			world.with(func() { world.inSync, world.err = false, test.err })
			world.service.Sync()
			world.wait(0)
			before := world.count()
			for i := range 605 {
				send(t, world.stream, uint64(i%2)*9)
				world.wait(100 * time.Millisecond)
			}
			world.wantSyncs(world.count()-before, test.want)
		})
	}
}

// TestKnownRevisionStorm checks that events do not cause much work, also
// if there is nothing to sync.
func TestKnownRevisionStorm(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.wait(tick)
		for range 100 {
			send(t, world.stream, 1)
			world.wait(100 * time.Millisecond)
		}
		if len(world.asked) > 3 {
			t.Errorf("%d comparisons in 10 seconds", len(world.asked))
		}
		world.wantSyncs(world.wait(status.IdleDelay), 1)
	})
}

func TestPauseWhileTheFileChanges(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.stamps = []string{"two"} })
		world.service.Sync()
		world.wait(settle / 2)
		if err := world.service.Pause(); err != nil {
			t.Fatal(err)
		}
		world.wantSyncs(world.wait(time.Minute), 0)
		world.want(status.Paused)
		if err := world.service.Resume(); err != nil {
			t.Fatal(err)
		}
		world.wantSyncs(world.wait(0), 1)
	})
}

// TestStreamsThatEndAtOnce checks the delays and the log for a server or a
// proxy that closes each event stream.
func TestStreamsThatEndAtOnce(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.start()
		go func() {
			for {
				select {
				case world.closed <- errBroken:
				case <-t.Context().Done():
					return
				}
			}
		}()
		// The delays are 5, 10, 20, 40 and then 60 seconds.
		world.wait(5*time.Minute + time.Second)
		if world.streams != 8 {
			t.Errorf("%d streams, want 8", world.streams)
		}
		if !slices.Equal(world.failed, []string{"event stream"}) {
			t.Errorf("failures %v, want one", world.failed)
		}
	})
}

// TestGoodStream checks the time after which a stream counts as good.
func TestGoodStream(t *testing.T) {
	for open, want := range map[time.Duration]int{time.Minute: 2, time.Minute - 1: 1} {
		run(t, func(t *testing.T, world *world) {
			world.start()
			send(t, world.closed, errBroken)
			world.wait(tick)
			world.wait(open)
			send(t, world.closed, errBroken)
			world.wait(0)
			if len(world.failed) != want {
				t.Errorf("%s: failures %v, want %d", open, world.failed, want)
			}
		})
	}
}

// TestWait checks that a program gets each change without polling.
func TestWait(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		report, number := world.service.Wait(ctx, 0)
		if report.State != status.Synced || number == 0 {
			t.Fatalf("report %+v, number %d", report, number)
		}
		start := time.Now()
		go func() {
			time.Sleep(time.Second)
			_ = world.service.Pause()
		}()
		report, next := world.service.Wait(ctx, number)
		if report.State != status.Paused || next != number+1 || time.Since(start) != time.Second {
			t.Errorf("report %+v, number %d after %s", report, next, time.Since(start))
		}
		// A second pause changes nothing.
		_ = world.service.Pause()
		if _, same := world.service.Wait(ctx, next); same != next || time.Since(start) != time.Minute {
			t.Errorf("number %d after %s", same, time.Since(start))
		}
	})
}

func TestNumberOfTheFirstReport(t *testing.T) {
	service, err := daemon.New(daemon.Config{Records: newWorld(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, number := service.Wait(context.Background(), 0); number != 1 {
		t.Errorf("number %d, want 1", number)
	}
}

func TestLive(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		if !world.service.Live() {
			t.Error("the stream is open")
		}
		send(t, world.closed, errBroken)
		world.wait(0)
		if world.service.Live() {
			t.Error("the stream is closed")
		}
	})
}

func TestCauseAndFirstFailure(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.err = replica.ErrNoToken })
		world.service.Sync()
		world.wait(0)
		first := time.Now()
		world.wait(time.Minute)
		report := world.service.Report()
		if report.Cause != status.CauseAccess || !report.Failing.Equal(first) {
			t.Errorf("report %+v, want a failure since %s", report, first)
		}
		// The cause stays in the file while the next sync runs.
		world.with(func() { world.duration = time.Hour })
		world.service.Sync()
		world.wait(0)
		world.stop()
		if world.report.Cause != status.CauseAccess || !world.report.Failing.Equal(first) {
			t.Errorf("saved report %+v", world.report)
		}
		world.duration, world.err = 0, nil
		world.start()
		world.wait(tick)
		if report := world.service.Report(); report.Cause != "" || !report.Failing.IsZero() {
			t.Errorf("report %+v after a success", report)
		}
	})
}

// TestSyncNowDuringAPause does one sync and stays paused.
func TestSyncNowDuringAPause(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		_ = world.service.Pause()
		world.with(func() { world.duration = time.Second })
		world.service.SyncNow()
		world.wantSyncs(world.wait(0), 1)
		world.want(status.Synchronizing)
		world.wait(time.Second)
		world.want(status.Paused)
		// The next sync needs another click.
		world.service.Sync()
		world.service.LocalChanged()
		world.wantSyncs(world.wait(time.Hour), 0)
		world.with(func() { world.duration, world.err = 0, replica.ErrLocked })
		world.service.SyncNow()
		world.wantSyncs(world.wait(0), 1)
		report := world.service.Report()
		if report.State != status.Paused || report.Cause != status.CauseLocked || report.Message == "" {
			t.Errorf("report %+v, want the reason of the failure", report)
		}
		world.wantSyncs(world.wait(time.Hour), 0)
	})
}

// TestSyncNowWhileTheFileChanges pauses before and after the click.
func TestSyncNowWhileTheFileChanges(t *testing.T) {
	for name, clicks := range map[string][]func(*daemon.Service){
		"click, then pause": {(*daemon.Service).SyncNow, pauseNow},
		"pause, then click": {(*daemon.Service).Sync, pauseNow, (*daemon.Service).SyncNow},
	} {
		run(t, func(t *testing.T, world *world) {
			world.settled()
			world.with(func() { world.stamps = []string{"two"} })
			before := world.count()
			for _, click := range clicks {
				click(world.service)
				world.wait(settle / 4)
			}
			world.wait(time.Minute)
			if got := world.count() - before; got != 1 {
				t.Errorf("%s: %d syncs, want 1", name, got)
			}
			world.want(status.Paused)
		})
	}
}

func pauseNow(service *daemon.Service) { _ = service.Pause() }

// TestNoFileInTheSettings does not wait for a file after the user removed
// the copy, also not in the middle of a wait.
func TestNoFileInTheSettings(t *testing.T) {
	run(t, func(t *testing.T, world *world) {
		world.settled()
		world.with(func() { world.stamps, world.err = []string{unset}, replica.ErrNotConfigured })
		world.service.Sync()
		world.wantSyncs(world.wait(0), 0)
		if report := world.service.Report(); report.State != status.Error || report.Cause != status.CauseSetup {
			t.Fatalf("report %+v at once", report)
		}
		world.with(func() { world.stamps = []string{"two", unset} })
		world.service.Sync()
		world.wantSyncs(world.wait(settle), 0)
		if report := world.service.Report(); report.State != status.Error || report.Cause != status.CauseSetup {
			t.Errorf("report %+v after one look", report)
		}
	})
}

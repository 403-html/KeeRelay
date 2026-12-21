// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
)

const patience = 20 * time.Second

// lockedBuffer collects the log of a daemon.
type lockedBuffer struct {
	lock sync.Mutex
	data bytes.Buffer
}

func (buffer *lockedBuffer) Write(data []byte) (int, error) {
	buffer.lock.Lock()
	defer buffer.lock.Unlock()
	return buffer.data.Write(data)
}

func (buffer *lockedBuffer) String() string {
	buffer.lock.Lock()
	defer buffer.lock.Unlock()
	return buffer.data.String()
}

// network is a connection to the server that a test can cut.
type network struct {
	handler http.Handler
	lock    sync.Mutex
	down    bool
	cut     chan struct{}
}

func newNetwork(handler http.Handler) *network {
	return &network{handler: handler, cut: make(chan struct{})}
}

func (network *network) set(down bool) {
	network.lock.Lock()
	defer network.lock.Unlock()
	network.down = down
	if down {
		close(network.cut)
		return
	}
	network.cut = make(chan struct{})
}

// streamWriter sends each write to the client at once.
type streamWriter struct {
	header http.Header
	pipe   *io.PipeWriter
	ready  chan int
}

func (writer streamWriter) Header() http.Header            { return writer.header }
func (writer streamWriter) Write(data []byte) (int, error) { return writer.pipe.Write(data) }
func (writer streamWriter) WriteHeader(code int)           { writer.ready <- code }
func (writer streamWriter) Flush()                         {}

// RoundTrip calls the server without a network.
func (network *network) RoundTrip(request *http.Request) (*http.Response, error) {
	network.lock.Lock()
	down, cut := network.down, network.cut
	network.lock.Unlock()
	if down {
		return nil, errors.New("no route to host")
	}
	if request.URL.Path != "/v1/events" {
		recorder := httptest.NewRecorder()
		network.handler.ServeHTTP(recorder, request)
		return recorder.Result(), nil
	}
	ctx, cancel := context.WithCancel(request.Context())
	reader, pipe := io.Pipe()
	writer := streamWriter{header: http.Header{}, pipe: pipe, ready: make(chan int, 1)}
	go func() {
		network.handler.ServeHTTP(writer, request.WithContext(ctx))
		_ = pipe.Close()
	}()
	go func() {
		defer cancel()
		select {
		case <-cut:
		case <-ctx.Done():
		}
		_ = reader.CloseWithError(errors.New("connection reset"))
	}()
	return &http.Response{StatusCode: <-writer.ready, Header: writer.header, Body: reader, Request: request}, nil
}

// background is a machine with a running daemon.
type background struct {
	*machine
	network *network
	log     *lockedBuffer
	stop    func()
}

func (machine *machine) startDaemon() *background {
	machine.t.Helper()
	machine.lockTries = lockTries
	background := &background{machine: machine, network: newNetwork(machine.handler), log: &lockedBuffer{}}
	program := machine.program(background.log)
	program.transport = func([]byte) (http.RoundTripper, error) { return background.network, nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- program.run(ctx, []string{"daemon"}) }()
	background.stop = sync.OnceFunc(func() {
		cancel()
		if code := <-done; code != exitOK {
			machine.t.Errorf("the daemon ended with %d: %s", code, background.log)
		}
	})
	machine.t.Cleanup(background.stop)
	return background
}

func (background *background) report() (status.Report, error) {
	dir := filepath.Join(background.env[envDir], ipc.DirName)
	return ipc.Call(context.Background(), dir, ipc.Request{Command: ipc.Status})
}

// wait polls until the daemon has the state and the check is true.
func (background *background) wait(state status.State, check func() bool) status.Report {
	background.t.Helper()
	var report status.Report
	var err error
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		report, err = background.report()
		if err == nil && report.State == state && check() {
			return report
		}
	}
	background.t.Fatalf("report %+v, %v, want %s. Log:\n%s", report, err, state, background.log)
	return report
}

func always() bool { return true }

func (background *background) revision(number uint64) func() bool {
	return func() bool {
		report, err := background.report()
		return err == nil && report.Revision == number
	}
}

func (machine *machine) secret() string {
	entry := &machine.open().Content.Root.Groups[0].Entries[0]
	return entry.GetContent("Password")
}

// daemons returns two devices at revision 1 with running daemons.
func daemons(t *testing.T) (*background, *background) {
	t.Helper()
	handler := newHandler(t, &bytes.Buffer{})
	first, second := newMachine(t, handler), newMachine(t, handler)
	first.create()
	first.run(exitOK, "init", "-server", serverURL, first.path)
	second.run(exitOK, "init", "-server", serverURL, second.path)
	home, travel := first.startDaemon(), second.startDaemon()
	home.wait(status.Synced, home.revision(1))
	travel.wait(status.Synced, travel.revision(1))
	return home, travel
}

func TestDaemonSyncsBothWays(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	home.edit("second-pass")
	travel.wait(status.Synced, travel.revision(2))
	if got := travel.secret(); got != "second-pass" {
		t.Fatalf("password %q", got)
	}
	// Without a server, the user continues to work on the local file.
	travel.network.set(true)
	travel.edit("third-pass")
	travel.wait(status.Offline, always)
	travel.want(travel.run(exitOK, "status"), "Daemon:   offline", "Changed:  yes")
	travel.network.set(false)
	travel.run(exitOK, "resume")
	// After a download, only the password shows that the edit is not stale.
	travel.wait(status.Locked, always)
	travel.run(exitOK, "unlock")
	home.wait(status.Synced, home.revision(3))
	if got := home.secret(); got != "third-pass" {
		t.Fatalf("password %q", got)
	}
	// The daemons do not answer their own writes with new revisions.
	time.Sleep(300 * time.Millisecond)
	home.wait(status.Synced, home.revision(3))
}

func TestDaemonMergesAfterUnlock(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	travel.run(exitOK, "pause")
	home.edit("home-pass")
	home.wait(status.Synced, home.revision(2))
	travel.edit("travel-pass")
	travel.want(travel.run(exitOK, "status"), "Daemon:   paused")
	travel.run(exitOK, "resume")
	travel.wait(status.Locked, always)
	travel.env[envPassword] = "wrong-password"
	travel.want(travel.run(exitError, "unlock"), "the password or the key file is wrong")
	delete(travel.env, envPassword)
	travel.run(exitOK, "unlock")
	travel.wait(status.Conflict, func() bool { return travel.secret() == "travel-pass" })
	travel.want(travel.run(exitConflicts, "status"), "Daemon:   conflict")
	// The daemon continues after the choice, without another command.
	travel.want(travel.run(exitError, "resolve", "-all", "remote"), "run conflicts")
	// Only this command shows the titles.
	log := travel.output.String()
	travel.run(exitConflicts, "conflicts")
	travel.output.Reset()
	travel.output.WriteString(log)
	travel.run(exitOK, "resolve", "-all", "remote")
	travel.wait(status.Synced, func() bool { return travel.secret() == "home-pass" })
	travel.run(exitOK, "lock")
	for _, side := range []*background{home, travel} {
		side.stop()
		side.output.WriteString(side.log.String())
		side.wantNoSecrets(master, "wrong-password", "home-pass", "travel-pass", "GitHub", notes, seed)
	}
}

func TestDaemonWaitsForThePasswordManager(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	lock := dbfile.LockFiles(travel.path)[0]
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home.edit("second-pass")
	travel.wait(status.Waiting, always)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	// The removal of the lock file is an event.
	travel.wait(status.Synced, func() bool { return travel.secret() == "second-pass" })
}

func TestDaemonProtectsTheVault(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	if err := os.Remove(home.path); err != nil {
		t.Fatal(err)
	}
	report := home.wait(status.Away, always)
	if !strings.Contains(report.Message, "missing") {
		t.Errorf("message %q", report.Message)
	}
	home.want(home.run(exitOK, "init"), "Restored")
	home.wait(status.Synced, always)
	good, err := os.ReadFile(home.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home.path, good[:len(good)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	report = home.wait(status.Error, always)
	if !strings.Contains(report.Message, "corrupt") {
		t.Errorf("message %q", report.Message)
	}
	travel.wait(status.Synced, travel.revision(1))
	if got := travel.secret(); got != "first-pass" {
		t.Errorf("password %q", got)
	}
	if err := os.WriteFile(home.path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	home.wait(status.Synced, home.revision(1))
}

func TestDaemonAfterAReset(t *testing.T) {
	t.Parallel()
	home, _ := daemons(t)
	home.want(home.run(exitOK, "reset"), "disconnected")
	report := home.wait(status.Error, always)
	if !strings.Contains(report.Message, "run init") {
		t.Errorf("message %q", report.Message)
	}
	// The local file does not depend on the server.
	if got := home.secret(); got != "first-pass" {
		t.Errorf("password %q", got)
	}
}

func TestDaemonLog(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	log := newLog(&out, true, "")
	log.Started(status.Report{State: status.Pending, Revision: 4})
	log.Changed(status.Report{State: status.Conflict, Revision: 4, Conflicts: 2, Message: "one"})
	log.Completed(client.Result{Operations: []replica.Operation{replica.Upload}, Base: replica.Synced{Revision: 5}})
	log.Completed(client.Result{Dropped: true})
	want := "level=INFO msg=started state=pending revision=4\n" +
		"level=INFO msg=status state=conflict revision=4 conflicts=2 message=one\n" +
		"level=INFO msg=sync operations=[upload] revision=5\n" +
		"level=INFO msg=sync operations=[] revision=0 dropped_choices=true\n"
	if out.String() != want {
		t.Errorf("log:\n%s\nwant:\n%s", out.String(), want)
	}
	out.Reset()
	newLog(&out, false, "").Started(status.Report{})
	if !strings.HasPrefix(out.String(), "time=") {
		t.Errorf("log without a time: %s", out.String())
	}
}

// TestDaemonChecksWithThePassword copies another database over the file.
func TestDaemonChecksWithThePassword(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	home.run(exitOK, "unlock")
	home.create()
	report := home.wait(status.Error, always)
	if !strings.Contains(report.Message, "another database") {
		t.Errorf("message %q", report.Message)
	}
	travel.wait(status.Synced, travel.revision(1))
	if got := travel.secret(); got != "first-pass" {
		t.Errorf("password %q", got)
	}
}

func TestMasterKeys(t *testing.T) {
	t.Parallel()
	var keys masterKeys
	locks := keys.count()
	keys.forget()
	if err := keys.set("late", locks); !errors.Is(err, errLockedAgain) || keys.ready() {
		t.Errorf("error %v, ready %t after a lock", err, keys.ready())
	}
	if err := keys.set("new", keys.count()); err != nil || !keys.ready() {
		t.Errorf("error %v, ready %t", err, keys.ready())
	}
}

func TestSharedTransport(t *testing.T) {
	t.Parallel()
	made := 0
	shared := sharedTransport{make: func([]byte) (http.RoundTripper, error) {
		made++
		return &http.Transport{}, nil
	}}
	for _, caPEM := range []string{"one", "one", "two"} {
		if _, err := shared.get([]byte(caPEM)); err != nil {
			t.Fatal(err)
		}
	}
	if made != 2 {
		t.Errorf("%d transports, want 2", made)
	}
}

// TestConnectionSettings replaces the CA file at the same path.
func TestConnectionSettings(t *testing.T) {
	t.Parallel()
	machine := newMachine(t, newHandler(t, &bytes.Buffer{}))
	machine.create()
	machine.run(exitOK, "init", "-server", serverURL, machine.path)
	caPath := filepath.Join(machine.env[envDir], "ca.pem")
	machine.config("server: " + serverURL + "\ndatabase: ../vault.kdbx\nca_file: ca.pem\n")
	program := machine.program(io.Discard)
	program.store = devicestore.Store{Dir: machine.env[envDir]}
	linked := linkedVault{program: program, keys: &masterKeys{}}
	if _, err := linked.connection(); err == nil {
		t.Error("a missing CA file is not an error")
	}
	var found []connection
	for _, text := range []string{"one", "one", "two"} {
		if err := os.WriteFile(caPath, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		now, err := linked.connection()
		if err != nil {
			t.Fatal(err)
		}
		found = append(found, now)
	}
	if found[0] != found[1] || found[1] == found[2] {
		t.Errorf("connections %+v", found)
	}
}

func TestOneDaemon(t *testing.T) {
	t.Parallel()
	home, _ := daemons(t)
	home.want(home.run(exitError, "daemon"), "already running")
	home.want(home.run(exitError, "daemon", "what"), "unknown daemon command")
	home.run(exitOK, "daemon", "stop")
	home.stop()
	home.want(home.run(exitError, "pause"), "not running")
	home.want(home.run(exitError, "unlock"), "not running")
	home.want(home.run(exitOK, "status"), "Daemon:   not running")
	// A pause stays after a restart.
	again := home.startDaemon()
	again.wait(status.Synced, always)
	again.run(exitOK, "pause")
	again.stop()
	home.startDaemon().wait(status.Paused, always)
}

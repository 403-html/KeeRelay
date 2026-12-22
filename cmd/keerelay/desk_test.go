// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/403-html/keerelay/adapter/httpclient"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

func (background *background) client() ipc.Client {
	return ipc.Client{Dir: filepath.Join(background.env[envDir], ipc.DirName)}
}

// digest returns the digest of a revision in the list of the server.
func (background *background) digest(number uint64) string {
	background.t.Helper()
	revs, err := background.client().Revisions(context.Background())
	check(background.t, err)
	rev, err := vault.Find(revs, number)
	check(background.t, err)
	return rev.SHA256
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestDeskResolvesConflicts does the steps of the tray client.
func TestDeskResolvesConflicts(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	desk, ctx := travel.client(), context.Background()
	check(t, desk.Pause(ctx, true))
	home.edit("home-pass")
	home.wait(status.Synced, home.revision(2))
	travel.edit("travel-pass")
	check(t, desk.Pause(ctx, false))
	travel.wait(status.Locked, always)
	check(t, desk.Unlock(ctx, master))
	travel.wait(status.Conflict, always)
	if err := desk.Restore(ctx, 1, home.digest(1)); !errors.Is(err, replica.ErrUnresolved) {
		t.Errorf("error %v, want %v", err, replica.ErrUnresolved)
	}
	check(t, desk.Lock(ctx))
	if _, err := desk.Conflicts(ctx); !errors.Is(err, replica.ErrLocked) {
		t.Errorf("error %v, want %v", err, replica.ErrLocked)
	}
	check(t, desk.Unlock(ctx, master))
	items, err := desk.Conflicts(ctx)
	check(t, err)
	if len(items) != 1 || !strings.HasPrefix(items[0].Local.Name, "GitHub") || !items[0].Fields[0].Local.Secret {
		t.Fatalf("conflicts %+v", items)
	}
	text, err := json.Marshal(items)
	check(t, err)
	for _, secret := range []string{"home-pass", "travel-pass", seed, notes} {
		if bytes.Contains(text, []byte(secret)) {
			t.Errorf("the answer has the secret %q", secret)
		}
	}
	check(t, desk.Resolve(ctx, replica.KeyOf(items[0].Conflict), merge.ChoiceRemote))
	travel.wait(status.Synced, func() bool { return travel.secret() == "home-pass" })
}

func TestDeskRestores(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	ctx := context.Background()
	home.edit("second-pass")
	home.wait(status.Synced, home.revision(2))
	travel.wait(status.Synced, travel.revision(2))
	check(t, home.client().Restore(ctx, 1, home.digest(1)))
	if got := home.secret(); got != "first-pass" {
		t.Errorf("password %q", got)
	}
	home.wait(status.Synced, home.revision(3))
	revs, err := home.client().Revisions(ctx)
	check(t, err)
	if len(revs) != 3 || !revs[2].Mine || revs[2].RestoredFrom != 1 {
		t.Errorf("revisions %+v", revs)
	}
	// The other device does not trust old data without a question.
	report := travel.wait(status.Error, always)
	if report.Cause != status.CauseRestored || travel.secret() != "second-pass" {
		t.Errorf("report %+v", report)
	}
	check(t, travel.client().Restore(ctx, 3, home.digest(3)))
	travel.wait(status.Synced, func() bool { return travel.secret() == "first-pass" })
}

// TestDeskCountsDevices shows the number of other devices, and connects
// a revoked device again with a new code.
func TestDeskCountsDevices(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	desk, ctx := home.client(), context.Background()
	if others, err := desk.Others(ctx); err != nil || others != 1 {
		t.Fatalf("Others() = %d, %v", others, err)
	}
	health, err := travel.client().Health(ctx)
	check(t, err)
	check(t, home.handler.(testHandler).service.Revoke(health.DeviceID))
	if others, err := desk.Others(ctx); err != nil || others != 0 {
		t.Fatalf("Others() after a revoke = %d, %v", others, err)
	}
	check(t, travel.client().Sync(ctx))
	if report := travel.wait(status.Error, always); report.Cause != status.CauseAccess {
		t.Errorf("report %+v", report)
	}
	if _, err := travel.client().Others(ctx); !errors.Is(err, vault.ErrUnauthorized) {
		t.Errorf("Others() of a revoked device: %v", err)
	}
	// A new code connects the device again.
	if err := travel.client().Connect(ctx, setup.Link{Server: "", Database: "", Code: ""}); !errors.Is(err, replica.ErrNoToken) {
		t.Errorf("error %v", err)
	}
	code := newCode(t, travel.handler)
	check(t, travel.client().Connect(ctx, setup.Link{Server: "", Database: "", Code: code}))
	travel.wait(status.Synced, always)
	for _, side := range []*background{home, travel} {
		side.stop()
		side.output.WriteString(side.log.String())
		side.wantNoSecrets(code)
	}
}

// TestDeskSetsUpADevice starts a daemon without settings.
func TestDeskSetsUpADevice(t *testing.T) {
	t.Parallel()
	machine := newMachine(t, newHandler(t, &bytes.Buffer{}))
	machine.create()
	background, ctx := machine.startDaemon(), context.Background()
	desk := background.client()
	background.wait(status.Error, always)
	if err := desk.Connect(ctx, setup.Link{Server: "http://example.com", Database: machine.path, Code: "123-456"}); err == nil {
		t.Error("an address without TLS is not an error")
	}
	if err := desk.Connect(ctx, setup.Link{Server: serverURL, Database: machine.path, Code: "wrong"}); !errors.Is(err, vault.ErrNotACode) {
		t.Errorf("error %v", err)
	}
	if err := desk.Connect(ctx, setup.Link{Server: serverURL, Database: machine.path, Code: "999-999"}); !errors.Is(err, vault.ErrUnauthorized) {
		t.Errorf("error %v", err)
	}
	if _, err := os.Stat(filepath.Join(machine.env[envDir], "config.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failed connection wrote the settings: %v", err)
	}
	check(t, desk.Connect(ctx, setup.Link{Server: serverURL, Database: machine.path, Code: newCode(t, machine.handler)}))
	background.wait(status.Synced, background.revision(1))
	if _, err := ipc.Call(ctx, desk.Dir, ipc.Request{Command: "what"}); err == nil {
		t.Error("an unknown command is not an error")
	}
}

// TestDeskForgetsAWrongFile connects without a database first. A database
// that is not a copy of the vault does not stay in the settings.
func TestDeskForgetsAWrongFile(t *testing.T) {
	t.Parallel()
	home, _ := daemons(t)
	phone, ctx := newMachine(t, home.handler), context.Background()
	background := phone.startDaemon()
	desk := background.client()
	background.wait(status.Error, always)
	if _, err := desk.Revisions(ctx); err == nil {
		t.Error("there are revisions without a server")
	}
	check(t, desk.Connect(ctx, setup.Link{Server: serverURL, Code: newCode(t, home.handler)}))
	if revs, err := desk.Revisions(ctx); err != nil || len(revs) == 0 {
		t.Fatalf("revisions %v, %v", revs, err)
	}
	phone.create()
	before, err := os.ReadFile(phone.path)
	check(t, err)
	if err := desk.Connect(ctx, setup.Link{Database: phone.path}); !errors.Is(err, replica.ErrNoAncestor) {
		t.Fatalf("error %v", err)
	}
	after, err := os.ReadFile(phone.path)
	check(t, err)
	health, err := desk.Health(ctx)
	check(t, err)
	if health.Database != "" || health.Server != serverURL || !bytes.Equal(before, after) {
		t.Errorf("health %+v", health)
	}
	check(t, os.Remove(phone.path))
	check(t, desk.Connect(ctx, setup.Link{Database: phone.path}))
	health, err = desk.Health(ctx)
	check(t, err)
	if health.Database != phone.path || phone.secret() != "first-pass" {
		t.Errorf("health %+v", health)
	}
}

// TestDeskSyncsDuringAPause checks that only the user starts a sync then.
func TestDeskSyncsDuringAPause(t *testing.T) {
	t.Parallel()
	home, travel := daemons(t)
	desk, ctx := travel.client(), context.Background()
	check(t, desk.Pause(ctx, true))
	home.edit("second-pass")
	home.wait(status.Synced, home.revision(2))
	// The commands of the CLI send this after each change.
	_, err := ipc.Call(ctx, desk.Dir, ipc.Request{Command: ipc.Sync})
	check(t, err)
	time.Sleep(300 * time.Millisecond)
	if got := travel.secret(); got != "first-pass" {
		t.Errorf("password %q during a pause", got)
	}
	check(t, desk.Sync(ctx))
	travel.wait(status.Paused, func() bool { return travel.secret() == "second-pass" })
}

func TestProtectedTitle(t *testing.T) {
	version := merge.Version{Exists: true, Name: "bank", SecretName: true}
	if got := versionText(version, false); got != "(hidden)" {
		t.Errorf("text %q", got)
	}
	if got := versionText(version, true); got != `"bank"` {
		t.Errorf("text %q", got)
	}
}

// TestCodes adds one device with the tray client and one in a terminal.
func TestCodes(t *testing.T) {
	t.Parallel()
	home, _ := daemons(t)
	ctx := context.Background()
	phone := newMachine(t, home.handler)
	background := phone.startDaemon()
	if report := background.wait(status.Error, always); report.Cause != status.CauseSetup {
		t.Errorf("a new device has the cause %q", report.Cause)
	}
	desk := background.client()
	check(t, desk.Connect(ctx, setup.Link{Server: serverURL, Database: phone.path, Code: newCode(t, home.handler)}))
	if phone.secret() != "first-pass" {
		t.Error("the phone did not get the database")
	}
	tablet := newMachine(t, home.handler)
	tablet.answer = newCode(t, home.handler)
	tablet.want(tablet.run(exitOK, "init", "-server", serverURL, "-name", "tablet", tablet.path), `"tablet"`)
	tablet.env[envDir] = filepath.Join(tablet.dir, "other")
	tablet.want(tablet.run(exitError, "init", "-server", serverURL, filepath.Join(tablet.dir, "other.kdbx")), "A code works one time")
}

// TestDeskChecksTheHash keeps the certificate of a setup string. With
// another hash, it does not send the code.
func TestDeskChecksTheHash(t *testing.T) {
	t.Parallel()
	machine := newMachine(t, newHandler(t, &bytes.Buffer{}))
	machine.peeked = httpclient.Peeked{Certificate: []byte("certificate")}
	machine.create()
	background, ctx := machine.startDaemon(), context.Background()
	desk := background.client()
	background.wait(status.Error, always)
	code := newCode(t, machine.handler)
	link := setup.Link{Server: serverURL, Database: machine.path, Code: code, Hash: "AAAA-AAAA-AAAA-AAAA"}
	if err := desk.Connect(ctx, link); !errors.Is(err, setup.ErrMismatch) {
		t.Fatalf("another hash: %v", err)
	}
	link.Hash = setup.Hash(machine.peeked.Certificate)
	check(t, desk.Connect(ctx, link))
	background.wait(status.Synced, background.revision(1))
	settings, err := os.ReadFile(filepath.Join(machine.env[envDir], "config.yaml"))
	pemFile := filepath.Join(machine.env[envDir], "server.pem")
	if _, statErr := os.Stat(pemFile); err != nil || statErr != nil || !strings.Contains(string(settings), pemFile) {
		t.Errorf("settings %q: %v, %v", settings, err, statErr)
	}
}

// TestUntrustedHash adds the hash only to a certificate that the system
// does not trust.
func TestUntrustedHash(t *testing.T) {
	machine := newMachine(t, newHandler(t, &bytes.Buffer{}))
	machine.peeked = httpclient.Peeked{Certificate: []byte("certificate")}
	program := machine.program(&bytes.Buffer{})
	var untrusted setup.Untrusted
	err := program.untrusted(t.Context(), serverURL, replica.ErrCertificate)
	if !errors.As(err, &untrusted) || untrusted.Hash != setup.Hash([]byte("certificate")) {
		t.Errorf("error %v", err)
	}
	machine.peeked.Trusted = true
	if err := program.untrusted(t.Context(), serverURL, replica.ErrCertificate); errors.As(err, &untrusted) {
		t.Errorf("a trusted certificate has a hash: %v", err)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"github.com/403-html/keerelay/adapter/httpclient"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"

	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/fsstore"
	"github.com/403-html/keerelay/adapter/httpapi"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/setup"
)

const (
	serverURL = "https://keerelay.test"
	master    = "master-password"
	seed      = "JBSWY3DPEHPK3PXP"
	notes     = "the-secret-notes"
)

// handlerTransport calls the server without a network.
type handlerTransport struct{ handler http.Handler }

func (transport handlerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}

// memoryTokens is a credential store in memory.
type memoryTokens map[string]string

func (tokens memoryTokens) Set(device replica.Device, token string) error {
	tokens[device.Server+device.DeviceID] = token
	return nil
}

func (tokens memoryTokens) Delete(device replica.Device) error {
	delete(tokens, device.Server+device.DeviceID)
	return nil
}

func (tokens memoryTokens) Get(device replica.Device) (string, error) {
	if token, ok := tokens[device.Server+device.DeviceID]; ok {
		return token, nil
	}
	return "", replica.ErrNoToken
}

// machine is one device with its own directory and credential store.
type machine struct {
	t         *testing.T
	dir, path string
	tokens    memoryTokens
	handler   http.Handler
	// output collects all text that the commands print.
	output  bytes.Buffer
	prompts []string
	// answer is the code that the user types. Empty gives a new code.
	answer string
	env    map[string]string
	// peeked is the certificate of the server for a setup string.
	peeked httpclient.Peeked
	// creds open the database if it has a key file.
	creds *gkp.DBCredentials
	// lockTries is for a machine with a daemon.
	lockTries int
}

// testHandler is the API of a test server. The tests use the service for
// codes, as "keerelay-server code" does.
type testHandler struct {
	http.Handler
	service *relay.Service
}

func newHandler(t *testing.T, logs *bytes.Buffer) http.Handler {
	t.Helper()
	dir, hub := t.TempDir(), httpapi.NewHub()
	service, err := relay.New(relay.Config{},
		fsstore.Revisions{Dir: dir}, fsstore.Devices{Dir: dir}, hub)
	if err != nil {
		t.Fatal(err)
	}
	return testHandler{service: service, Handler: httpapi.New(httpapi.Config{
		Vault: service, Hub: hub, Logger: slog.New(slog.NewTextHandler(logs, nil)),
		MaxUpload: 1 << 20, KeepAlive: time.Second,
	})}
}

// newCode returns a code of the test server.
func newCode(t *testing.T, handler http.Handler) string {
	t.Helper()
	code, err := handler.(testHandler).service.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	return code.Text
}

func newMachine(t *testing.T, handler http.Handler) *machine {
	t.Helper()
	dir := t.TempDir()
	return &machine{
		t: t, dir: dir, path: filepath.Join(dir, "vault.kdbx"), handler: handler,
		tokens: memoryTokens{}, env: map[string]string{envDir: filepath.Join(dir, "config")},
	}
}

// run runs one command like a new process and returns its output.
func (machine *machine) run(code int, args ...string) string {
	machine.t.Helper()
	var output bytes.Buffer
	got := machine.program(&output).run(context.Background(), args)
	machine.output.Write(output.Bytes())
	if got != code {
		machine.t.Fatalf("%v: exit status %d, want %d: %s", args, got, code, output.String())
	}
	return output.String()
}

func (machine *machine) program(output io.Writer) *program {
	return &program{
		out: output, errs: output, tokens: machine.tokens, pause: pause, lockTries: machine.lockTries,
		getenv: func(key string) string { return machine.env[key] },
		secret: func(_ context.Context, text string) (string, error) {
			machine.prompts = append(machine.prompts, text)
			if strings.HasPrefix(text, "Code for") {
				return cmp.Or(machine.answer, newCode(machine.t, machine.handler)), nil
			}
			return master, nil
		},
		transport: func([]byte) (http.RoundTripper, error) {
			return handlerTransport{machine.handler}, nil
		},
		peek:        func(context.Context, string) (httpclient.Peeked, error) { return machine.peeked, nil },
		daemonTimes: times{tick: 20 * time.Millisecond, settle: 50 * time.Millisecond, recheck: 50 * time.Millisecond},
		manage:      func(context.Context, string, ...string) error { return nil },
	}
}

func (machine *machine) want(output string, parts ...string) {
	machine.t.Helper()
	for _, part := range parts {
		if !strings.Contains(output, part) {
			machine.t.Fatalf("output %q does not have %q", output, part)
		}
	}
}

func (machine *machine) open() *gkp.Database {
	machine.t.Helper()
	creds := machine.creds
	if creds == nil {
		creds = gkp.NewPasswordCredentials(master)
	}
	db, err := kdbxfile.Open(machine.path, creds)
	if err != nil {
		machine.t.Fatal(err)
	}
	return db
}

func (machine *machine) edit(password string) {
	machine.t.Helper()
	db := machine.open()
	entry := &db.Content.Root.Groups[0].Entries[0]
	entry.Values[entry.GetIndex("Password")].Value.Content = password
	entry.Times.LastModificationTime = &wrappers.TimeWrapper{Time: time.Now()}
	if err := kdbxfile.Save(db, machine.path); err != nil {
		machine.t.Fatal(err)
	}
}

func (machine *machine) create() {
	machine.t.Helper()
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	db.Credentials = gkp.NewPasswordCredentials(master)
	secret := wrappers.NewBoolWrapper(true)
	entry := gkp.NewEntry()
	entry.Values = []gkp.ValueData{
		{Key: "Title", Value: gkp.V{Content: "GitHub\u202e"}},
		{Key: "Password", Value: gkp.V{Content: "first-pass", Protected: secret}},
		{Key: "otp", Value: gkp.V{Content: seed, Protected: secret}},
		{Key: "Notes", Value: gkp.V{Content: notes}},
	}
	db.Content.Root.Groups[0].Entries = []gkp.Entry{entry}
	if err := kdbxfile.Save(db, machine.path); err != nil {
		machine.t.Fatal(err)
	}
}

// wantNoSecrets checks the output and all files of the device.
func (machine *machine) wantNoSecrets(secrets ...string) {
	machine.t.Helper()
	for _, token := range machine.tokens {
		secrets = append(secrets, token)
	}
	check := func(name string, data []byte) {
		for _, secret := range secrets {
			if bytes.Contains(data, []byte(secret)) {
				machine.t.Errorf("%s has the secret %q", name, secret)
			}
		}
	}
	check("the output", machine.output.Bytes())
	err := filepath.WalkDir(machine.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		check(path, data)
		return err
	})
	if err != nil {
		machine.t.Fatal(err)
	}
}

// allSecrets are the secrets that no output and no file can have.
var allSecrets = []string{master, seed, notes, "first-pass", "home-pass", "travel-pass"}

// newMachines returns two devices with the same revision.
func newMachines(t *testing.T, logs *bytes.Buffer) (*machine, *machine) {
	t.Helper()
	handler := newHandler(t, logs)
	home, travel := newMachine(t, handler), newMachine(t, handler)
	home.create()
	home.want(home.run(exitOK, "init", "-server", serverURL, "-name", "home", home.path), `"home"`, "Uploaded", "revision 1")
	// The second device has a config that the user wrote.
	travel.config("server: " + serverURL + "/\ndatabase: ../vault.kdbx # my vault\n")
	travel.want(travel.run(exitOK, "init", "-name", "travel"), `"travel"`, "Downloaded", "revision 1")
	home.want(home.run(exitOK, "sync"), "Nothing to do")
	return home, travel
}

func (machine *machine) config(text string) {
	machine.t.Helper()
	dir := machine.env[envDir]
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(text), 0o600)); err != nil {
		machine.t.Fatal(err)
	}
}

// conflictID returns a short ID of the first stored conflict.
func (machine *machine) conflictID() string {
	machine.t.Helper()
	state, err := devicestore.Store{Dir: machine.env[envDir]}.Load()
	if err != nil {
		machine.t.Fatal(err)
	}
	return state.Conflict.Items[0].UUID[:8]
}

// TestTwoDevices runs the flow from the registration to the resolution
// of a conflict.
func TestTwoDevices(t *testing.T) {
	var logs bytes.Buffer
	home, travel := newMachines(t, &logs)
	travel.edit("travel-pass")
	travel.want(travel.run(exitOK, "sync", "-dry-run"), "Would upload")
	travel.run(exitOK, "sync")
	home.edit("home-pass")
	home.want(home.run(exitOK, "status"), "Changed:  yes")
	// The only question of each device is the code of its setup.
	if len(home.prompts) != 1 || len(travel.prompts) != 1 {
		t.Fatalf("a transfer asked for a secret: %v %v", home.prompts, travel.prompts)
	}
	home.want(home.run(exitConflicts, "sync"), "Nothing was published", "0 of 1", "no choice")
	home.want(home.run(exitConflicts, "conflicts"), "Password", "(hidden)", `GitHub\u202e`)
	home.want(home.run(exitConflicts, "status"), "0 of 1")
	home.wantNoSecrets(allSecrets...)
	home.want(home.run(exitConflicts, "conflicts", "-show-secrets"), "home-pass", "travel-pass")
	home.output.Reset()

	home.want(home.run(exitError, "resolve", "xx=local"), "no such conflict")
	home.want(home.run(exitOK, "resolve", home.conflictID()+"=remote"), "1 of 1")
	home.want(home.run(exitOK, "sync"), "Merged", "Uploaded", "revision 3")
	home.want(home.run(exitOK, "conflicts"), "no conflicts")
	travel.want(travel.run(exitOK, "sync"), "Downloaded")
	home.wantNoSecrets(allSecrets...)
	travel.wantNoSecrets(allSecrets...)
	for _, secret := range allSecrets {
		if strings.Contains(logs.String(), secret) {
			t.Error("the server log has a secret")
		}
	}
}

// TestInitAgain checks that a second init does only what is missing.
func TestInitAgain(t *testing.T) {
	var logs bytes.Buffer
	home, _ := newMachines(t, &logs)
	home.want(home.run(exitOK, "init"), "Nothing to do")
	if len(home.prompts) != 1 {
		t.Fatalf("a second init asked again: %v", home.prompts)
	}
	for id := range home.tokens {
		home.tokens[id] = "revoked"
	}
	home.want(home.run(exitError, "sync"), "unauthorized")
	home.want(home.run(exitOK, "init", "-name", "new"), `"new"`, "Nothing to do")
	home.config("server: https://other.test\ndatabase: ../vault.kdbx\n")
	home.want(home.run(exitError, "sync"), "new server address, run init")
	home.want(home.run(exitOK, "init"), "other.test", "Nothing to do")
}

func TestReset(t *testing.T) {
	var logs bytes.Buffer
	home, _ := newMachines(t, &logs)
	home.want(home.run(exitOK, "reset"), "disconnected", `The server revoked device "home"`)
	if len(home.tokens) != 0 {
		t.Error("the token stays after the reset")
	}
	home.want(home.run(exitError, "sync"), "run init")
	home.want(home.run(exitOK, "reset"), "disconnected")
	home.want(home.run(exitOK, "init"), "revision 1")
}

func TestErrors(t *testing.T) {
	var logs bytes.Buffer
	machine := newMachine(t, newHandler(t, &logs))
	machine.run(exitError)
	machine.want(machine.run(exitOK, "help"), "Usage")
	machine.run(exitOK, "sync", "-h")
	machine.want(machine.run(exitError, "push"), "unknown command")
	for _, name := range []string{"init", "sync", "status", "conflicts"} {
		machine.want(machine.run(exitError, name), "config.yaml needs server and database")
	}
	machine.want(machine.run(exitError, "init", "one", "two"), "one database")
	machine.run(exitError, "init", "-token", "secret")
	machine.want(machine.run(exitError, "init", "-server", "http://keerelay.test", machine.path), "https")
	machine.answer = " "
	machine.want(machine.run(exitError, "init", "-server", serverURL), "code is empty")
	machine.answer = "wrong-token"
	machine.want(machine.run(exitError, "init"), "not a code")
	machine.answer = "999-999"
	machine.want(machine.run(exitError, "init"), "does not accept this code")
	machine.answer = ""
	machine.want(machine.run(exitError, "init"), "the vault is empty")
	machine.create()
	machine.run(exitOK, "init")
	machine.want(machine.run(exitError, "resolve"), "-all")
	machine.want(machine.run(exitError, "resolve", "-all", "local"), "no such conflict")
	machine.config("token: secret\n")
	machine.want(machine.run(exitError, "sync"), "config.yaml")
}

func TestExpand(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	dir, absolute := t.TempDir(), filepath.Join(t.TempDir(), "vault.kdbx")
	program := &program{store: devicestore.Store{Dir: dir}}
	for path, want := range map[string]string{
		"": "", absolute: absolute, "~/vault.kdbx": filepath.Join(home, "vault.kdbx"),
		"vault.kdbx": filepath.Join(dir, "vault.kdbx"),
	} {
		if got, err := program.expand(path); err != nil || got != want {
			t.Errorf("expand(%q) = %q, %v, want %q", path, got, err, want)
		}
	}
}

func TestOneCommandAtATime(t *testing.T) {
	machine := newMachine(t, nil)
	lock, err := filelock.Lock(machine.env[envDir])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	machine.want(machine.run(exitError, "sync"), "another keerelay command")
}

// TestPasswordFromEnvironment checks that a wrong variable does not
// cause a question or a second attempt.
func TestPasswordFromEnvironment(t *testing.T) {
	machine := newMachine(t, nil)
	program := &program{getenv: func(string) string { return master }}
	ask := program.ask(context.Background(), "")
	if _, err := ask("test", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := ask("test", 1); !errors.Is(err, replica.ErrCredentials) {
		t.Fatalf("error %v for the second attempt", err)
	}
	if len(machine.prompts) != 0 {
		t.Fatal("the command asked for a password")
	}
}

// TestSecretsFromAPipe reads one line for each secret.
func TestSecretsFromAPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("one\r\ntwo"), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	var output bytes.Buffer
	prompt := newPrompt(input, &output)
	for _, want := range []string{"one", "two"} {
		if got, err := prompt.secret(context.Background(), "x"); err != nil || got != want {
			t.Fatalf("secret %q, %v, want %q", got, err, want)
		}
	}
	if _, err := prompt.secret(context.Background(), "x"); err == nil {
		t.Fatal("an empty pipe gave a secret")
	}
}

// TestOpenedFromDesktop starts the tray only without a command, a copy
// and a terminal.
func TestOpenedFromDesktop(t *testing.T) {
	yes, never := func() bool { return true }, func() bool { return false }
	for _, test := range []struct {
		desktop  func() bool
		copyName string
		args     []string
		want     []string
	}{
		{desktop: yes, want: []string{trayCommand, "-daemon"}},
		{desktop: never},
		{},
		{desktop: yes, copyName: "usb"},
		{desktop: yes, args: []string{"status"}, want: []string{"status"}},
	} {
		program := &program{fromDesktop: test.desktop, copyName: test.copyName}
		if got := program.defaults(test.args); !slices.Equal(got, test.want) {
			t.Errorf("%+v: %q", test, got)
		}
	}
}

// TestInitWithASetupString needs no prompt for the code, and keeps the
// certificate of the setup string.
func TestInitWithASetupString(t *testing.T) {
	machine := newMachine(t, newHandler(t, &bytes.Buffer{}))
	machine.create()
	machine.peeked = httpclient.Peeked{Certificate: []byte("certificate")}
	text := setup.String{Server: serverURL, Code: newCode(t, machine.handler), Hash: setup.Hash([]byte("certificate"))}.Text()
	machine.want(machine.run(exitError, "init", "-server", text+"X", machine.path),
		"does not match")
	machine.want(machine.run(exitOK, "init", "-server", text, machine.path), "Uploaded")
	settings, err := os.ReadFile(filepath.Join(machine.env[envDir], "config.yaml"))
	if len(machine.prompts) != 0 || err != nil || !strings.Contains(string(settings), "server.pem") ||
		!strings.Contains(string(settings), serverURL) {
		t.Errorf("prompts %q, settings %q: %v", machine.prompts, settings, err)
	}
}

// TestTooManyQuestions stops a command that asks again and again.
func TestTooManyQuestions(t *testing.T) {
	asked := 0
	user := func(context.Context, string) (string, error) { asked++; return "secret", nil }
	err := askUnlocked(t.Context(), user, func(secret asker) error {
		_, err := secret(t.Context(), fmt.Sprintf("question %d", asked))
		return err
	})
	if !errors.Is(err, errTooManyQuestions) || asked != maxQuestions {
		t.Errorf("%d questions: %v", asked, err)
	}
}

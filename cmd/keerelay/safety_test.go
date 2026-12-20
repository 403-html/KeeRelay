// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/filelock"
	"github.com/403-html/keerelay/adapter/kdbxfile"
)

// TestPrintable checks that text from a server cannot control a terminal
// and that an error is always one line.
func TestPrintable(t *testing.T) {
	var out, errs bytes.Buffer
	program := &program{out: &out, errs: &errs}
	program.printf("%s\n", "a\x1b[2J\u202e\u0085ż")
	if want := `a\x1b[2J\u202e\u0085ż` + "\n"; out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
	program.code(errors.New("bad\r\nMaster password: \a"))
	if want := `keerelay: bad Master password: \a` + "\n"; errs.String() != want {
		t.Errorf("error %q, want %q", errs.String(), want)
	}
}

// TestAdminTokenForANewServer checks that a new address never gets the
// token of the environment.
func TestAdminTokenForANewServer(t *testing.T) {
	var logs bytes.Buffer
	home, _ := newMachines(t, &logs)
	home.env[envAdminToken], home.answer = adminToken, "typed"
	asked := len(home.prompts)
	home.config("server: https://other.test\ndatabase: ../vault.kdbx\n")
	home.want(home.run(exitError, "init"), "unauthorized")
	if len(home.prompts) != asked+1 || !strings.Contains(home.prompts[asked], envAdminToken+" is not used") ||
		!strings.Contains(home.prompts[asked], "https://other.test") {
		t.Fatalf("questions %v", home.prompts)
	}
}

func TestLooseDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such mode")
	}
	var logs bytes.Buffer
	home, _ := newMachines(t, &logs)
	if err := os.Chmod(home.env[envDir], 0o777); err != nil {
		t.Fatal(err)
	}
	home.want(home.run(exitError, "sync"), "chmod 700")
}

// TestAcceptFlags checks that the messages name flags that exist.
func TestAcceptFlags(t *testing.T) {
	var logs bytes.Buffer
	home, _ := newMachines(t, &logs)
	home.want(home.run(exitOK, "sync", "-accept-revision", "1", "-accept-key"), "Nothing to do")
	if err := os.Remove(home.path); err != nil {
		t.Fatal(err)
	}
	home.want(home.run(exitOK, "init"), "Restored")
}

// rekey changes the master key to the password and a new key file.
func (machine *machine) rekey(name string) *gkp.DBCredentials {
	machine.t.Helper()
	db := machine.open()
	path := filepath.Join(machine.env[envDir], name)
	err := os.WriteFile(path, []byte(rand.Text()), 0o600)
	if err == nil {
		machine.creds, err = gkp.NewPasswordAndKeyCredentials(master, path)
	}
	db.Credentials = machine.creds
	if err = errors.Join(err, kdbxfile.Save(db, machine.path)); err != nil {
		machine.t.Fatal(err)
	}
	return machine.creds
}

// TestKeyFileChange merges after the user added a key file and after the
// user changed it.
func TestKeyFileChange(t *testing.T) {
	var logs bytes.Buffer
	home, travel := newMachines(t, &logs)
	config := "server: " + serverURL + "\ndatabase: ../vault.kdbx\nkey_file: "
	travel.edit("travel-pass")
	travel.run(exitOK, "sync")
	old := home.rekey("old.key")
	home.config(config + "old.key\n")
	home.want(home.run(exitOK, "sync"), "Merged")

	travel.run(exitOK, "sync")
	travel.creds = old
	travel.edit("second-pass")
	travel.run(exitOK, "sync")
	home.rekey("new.key")
	home.config(config + "new.key\n")
	home.want(home.run(exitError, "sync"), "the key file is wrong")
	home.config(config + "new.key\nold_key_file: old.key\n")
	home.want(home.run(exitOK, "sync"), "Merged")
	home.open()
}

func TestKeyFileOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "only.key")
	if err := os.WriteFile(path, []byte(rand.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	program := &program{getenv: func(string) string { return "" }, secret: func(context.Context, string) (string, error) {
		return "", nil
	}}
	if list, err := program.ask(context.Background(), path, "")("x", 0); err != nil || len(list) != 2 {
		t.Fatalf("%d credentials for a key file without a password, %v", len(list), err)
	}
	if _, err := program.ask(context.Background(), "missing.key")("x", 0); err == nil {
		t.Fatal("a missing key file is good")
	}
}

// TestQuestionsWithoutTheLock checks that the daemon and the tray client
// can work while a command waits for the user.
func TestQuestionsWithoutTheLock(t *testing.T) {
	var logs bytes.Buffer
	home, travel := newMachines(t, &logs)
	travel.edit("travel-pass")
	travel.run(exitOK, "sync")
	home.edit("home-pass")
	for _, command := range []string{"sync", "conflicts"} {
		var output bytes.Buffer
		program := home.program(&output)
		answers := []string{"wrong", master}
		program.secret = func(_ context.Context, text string) (string, error) {
			lock, err := filelock.Lock(home.env[envDir])
			if err != nil {
				t.Fatalf("%s: %q waits with the lock: %v", command, text, err)
			}
			defer func() { _ = lock.Close() }()
			if len(answers) == 0 {
				t.Fatalf("%s: one more question: %s", command, text)
			}
			answer := answers[0]
			answers = answers[1:]
			if strings.Contains(text, "is wrong") != (answer == master) {
				t.Errorf("%s: question %q", command, text)
			}
			return answer, nil
		}
		if code := program.run(context.Background(), []string{command}); code != exitConflicts || len(answers) != 0 {
			t.Errorf("%s: exit status %d, unused answers %q: %s", command, code, answers, output.String())
		}
	}
}

// TestStoppedQuestion ends a command that waits for a pipe.
func TestStoppedQuestion(t *testing.T) {
	input, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newPrompt(input, io.Discard).secret(ctx, "password"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"bytes"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

func (fix *fixture) code(t *testing.T) string {
	t.Helper()
	code, err := fix.service.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	if !code.Expires.Equal(fix.now.Add(20*time.Minute)) || code.Expires.Location() != time.UTC {
		t.Fatalf("code = %+v", code)
	}
	return code.Text
}

// other returns a code that is not this code.
func other(code string) string {
	if code[0] == '0' {
		return "1" + code[1:]
	}
	return "0" + code[1:]
}

func (fix *fixture) refuse(t *testing.T, code, client string) {
	t.Helper()
	if _, _, err := fix.service.Pair(code, "guest", client); !errors.Is(err, vault.ErrUnauthorized) {
		t.Fatalf("Pair() error = %v", err)
	}
}

func (fix *fixture) pair(t *testing.T, code, client string) vault.Device {
	t.Helper()
	device, _, err := fix.service.Pair(code, "phone", client)
	if err != nil {
		t.Fatalf("Pair() error = %v", err)
	}
	return device
}

// logs makes the service write its log to a buffer.
func (fix *fixture) logs() *bytes.Buffer {
	var logs bytes.Buffer
	fix.service.config.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	return &logs
}

func TestPair(t *testing.T) {
	fix := newFixture(t)
	fix.refuse(t, "", "a")
	fix.refuse(t, "000-000", "a")
	code := fix.code(t)
	if _, ok := vault.ParseCode(code); !ok || code[3] != '-' {
		t.Fatalf("code = %q", code)
	}
	device, token, err := fix.service.Pair(strings.ReplaceAll(code, "-", " "), " phone ", "a")
	if err != nil || device.Name != "phone" {
		t.Fatalf("Pair() = %+v, %v", device, err)
	}
	if got, err := fix.service.Authenticate(token); err != nil || got.DeviceID != device.DeviceID {
		t.Fatalf("Authenticate() = %+v, %v", got, err)
	}
	fix.refuse(t, code, "a")
	fix.pair(t, fix.code(t), "a")
}

// TestPairLogs shows the codes and the new devices, without the code and
// the token.
func TestPairLogs(t *testing.T) {
	fix := newFixture(t)
	logs := fix.logs()
	code := fix.code(t)
	device, token, err := fix.service.Pair(code, "phone", "a")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`"code made"`, `"device added" device=` + device.DeviceID} {
		if !strings.Contains(logs.String(), line) {
			t.Errorf("there is no %q in the log:\n%s", line, logs)
		}
	}
	if strings.Contains(logs.String(), code) || strings.Contains(logs.String(), token) {
		t.Error("the log has a secret")
	}
}

// TestCodeTries guesses until the code stops working for the client.
func TestCodeTries(t *testing.T) {
	fix := newFixture(t)
	for tries, works := range map[int]bool{4: true, 5: false} {
		code := fix.code(t)
		for range tries {
			fix.refuse(t, other(code), "a")
		}
		if _, _, err := fix.service.Pair(code, "phone", "a"); (err == nil) != works {
			t.Errorf("after %d wrong tries: %v", tries, err)
		}
		if tries == 5 {
			fix.pair(t, code, "b")
		}
	}
}

// TestCodeTotal guesses from many clients. Each client has its own count,
// so the code also has a count for all clients together.
func TestCodeTotal(t *testing.T) {
	fix := newFixture(t)
	logs := fix.logs()
	for wrong, works := range map[int]bool{29: true, 30: false} {
		code := fix.code(t)
		for i := range wrong {
			fix.refuse(t, other(code), strconv.Itoa(i/2))
		}
		if _, _, err := fix.service.Pair(code, "phone", "new"); (err == nil) != works {
			t.Errorf("after %d wrong tries: %v", wrong, err)
		}
	}
	if strings.Count(logs.String(), "too many wrong tries") != 1 {
		t.Errorf("log:\n%s", logs)
	}
	fix.code(t)
}

func TestCodeExpires(t *testing.T) {
	fix := newFixture(t)
	code := fix.code(t)
	fix.now = fix.now.Add(20 * time.Minute)
	fix.refuse(t, code, "a")
	code = fix.code(t)
	fix.now = fix.now.Add(20*time.Minute - time.Nanosecond)
	fix.pair(t, code, "a")
}

// TestOneOpenCode gives the same code until it is used or ends.
func TestOneOpenCode(t *testing.T) {
	fix := newFixture(t)
	random := fix.service.config.Random
	fix.service.config.Random = strings.NewReader("\x00\x00\x01")
	first := fix.code(t)
	if again := fix.code(t); first != "000-001" || again != first {
		t.Fatalf("codes %q and %q", first, again)
	}
	// The new device needs random data for its ID and token.
	fix.service.config.Random = random
	fix.pair(t, first, "a")
	fix.service.config.Random = strings.NewReader("\x00\x00\x02")
	if next := fix.code(t); next != "000-002" {
		t.Fatalf("code after the use = %q", next)
	}
	fix.now = fix.now.Add(codeTime)
	if _, err := fix.service.NewCode(); err == nil {
		t.Fatal("NewCode() without random data did not fail")
	}
}

// TestFailedPair keeps the code after an error that is not a wrong code.
// A bad name uses no try, also with a wrong code.
func TestFailedPair(t *testing.T) {
	fix := newFixture(t)
	code := fix.code(t)
	for range codeTries {
		for _, try := range []string{code, other(code)} {
			if _, _, err := fix.service.Pair(try, " ", "a"); !errors.Is(err, vault.ErrBadRequest) {
				t.Fatalf("Pair() without a name: %v", err)
			}
		}
	}
	fix.devices.failSave = true
	if _, _, err := fix.service.Pair(code, "phone", "a"); !errors.Is(err, errBoom) {
		t.Fatalf("Pair() error = %v", err)
	}
	fix.devices.failSave = false
	fix.pair(t, code, "a")
}

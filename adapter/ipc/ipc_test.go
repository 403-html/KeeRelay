// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package ipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/status"
)

// serve runs a daemon that answers with the revision 7.
func serve(t *testing.T, handler Handler) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	listener, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Serve(ctx, listener, handler)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return dir
}

func echo(_ context.Context, request Request) (Response, error) {
	if request.Command != Unlock || request.Password != "pass" {
		return Response{}, ErrCommand
	}
	return Response{Report: status.Report{State: status.Synced, Revision: 7}}, nil
}

func TestCall(t *testing.T) {
	dir := serve(t, echo)
	report, err := Call(context.Background(), dir, Request{Command: Unlock, Password: "pass"})
	if err != nil || report.Revision != 7 {
		t.Fatalf("report %+v, %v", report, err)
	}
	_, err = Call(context.Background(), dir, Request{Command: "other"})
	if err == nil || err.Error() != ErrCommand.Error() {
		t.Fatalf("error %v", err)
	}
}

func TestNoDaemon(t *testing.T) {
	dir := t.TempDir()
	if _, err := Call(context.Background(), dir, Request{Command: Status}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("error %v", err)
	}
	// A crash leaves the socket file. The next daemon replaces it.
	for range 2 {
		listener, err := Listen(dir)
		if err != nil {
			t.Fatal(err)
		}
		if socket, ok := listener.(*net.UnixListener); ok {
			socket.SetUnlinkOnClose(false)
		}
		_ = listener.Close()
		if _, err := Call(context.Background(), dir, Request{Command: Status}); !errors.Is(err, ErrNotRunning) {
			t.Errorf("error %v", err)
		}
	}
}

func TestOnlyTheUserHasAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such modes")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	listener, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	for path, want := range map[string]os.FileMode{dir: dirMode, filepath.Join(dir, socketFile): socketMode} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has the mode %o, want %o", path, got, want)
		}
	}
}

// TestBadRequests checks that a bad client does not stop the daemon.
func TestBadRequests(t *testing.T) {
	dir := serve(t, echo)
	for text, want := range map[string]string{
		"not json\n":                                     "",
		strings.Repeat("x", maxMessage+1) + "\n":         "",
		`{"version":9,"command":"unlock"}` + "\n":        ErrProtocol.Error(),
		`{"version":1,"command":"unlock","password":1}`:  "",
		`{"version":1,"command":"what"}` + "\n" + "more": ErrCommand.Error(),
	} {
		conn, err := net.Dial("unix", filepath.Join(dir, socketFile))
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(sendTime))
		_, _ = conn.Write([]byte(text))
		if half, ok := conn.(*net.UnixConn); ok {
			_ = half.CloseWrite()
		}
		var response Response
		err = receive(conn, &response, maxMessage)
		if (err != nil) != (want == "") || response.Error != want {
			t.Errorf("%.40q: response %+v, %v", text, response, err)
		}
		_ = conn.Close()
	}
	if _, err := Call(context.Background(), dir, Request{Command: Unlock, Password: "pass"}); err != nil {
		t.Error(err)
	}
}

// TestClientIsGone stops a command while the daemon works on it.
func TestClientIsGone(t *testing.T) {
	started, ended := make(chan struct{}), make(chan struct{})
	dir := serve(t, func(ctx context.Context, _ Request) (Response, error) {
		close(started)
		<-ctx.Done()
		close(ended)
		return Response{}, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-started; cancel() }()
	if _, err := Call(ctx, dir, Request{Command: Unlock}); err == nil {
		t.Error("a stopped call did not fail")
	}
	<-ended
}

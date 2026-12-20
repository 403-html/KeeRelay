// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package ipc connects the programs of one user to the daemon. It uses a
// Unix socket in a private directory, also on Windows.
package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/status"
)

// Version is the version of the protocol.
const Version = 1

// Commands of the daemon.
const (
	Status = "status"
	Sync   = "sync"
	Pause  = "pause"
	Resume = "resume"
	Unlock = "unlock"
	Lock   = "lock"
	Stop   = "stop"
)

// Limits of the protocol.
const (
	socketFile = "daemon.sock"
	dirMode    = 0o700
	socketMode = 0o600
	maxMessage = 64 << 10
	maxClients = 16
	sendTime   = 5 * time.Second
	// unlockTime includes the key derivation of an unlock.
	unlockTime = time.Minute
	retryDelay = 100 * time.Millisecond
)

// Errors of the connection.
var (
	ErrNotRunning = errors.New("the daemon is not running, run \"keerelay daemon\"")
	ErrPeer       = errors.New("the other program belongs to another user")
	ErrProtocol   = errors.New("the daemon has another version, restart it")
	ErrCommand    = errors.New("unknown command")
)

// Request is one line of JSON from a client.
type Request struct {
	Version int    `json:"version"`
	Command string `json:"command"`
	// Password is only for Unlock.
	Password string `json:"password,omitempty"`
}

// Response is one line of JSON from the daemon.
type Response struct {
	Version int           `json:"version"`
	Error   string        `json:"error,omitempty"`
	Report  status.Report `json:"report"`
}

// Handler runs a command and returns the report after it.
type Handler func(ctx context.Context, request Request) (status.Report, error)

// Listen makes the socket in the directory. The caller must hold a lock
// on the directory, because Listen removes an old socket.
func Listen(dir string) (net.Listener, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	// The directory keeps other users away before the socket has its mode.
	if err := os.Chmod(dir, dirMode); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, socketFile)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("the path of the socket is possibly too long: %w", err)
	}
	if err := os.Chmod(path, socketMode); err != nil {
		return nil, errors.Join(err, listener.Close())
	}
	return listener, nil
}

// Serve answers requests until the context ends. It closes the listener.
func Serve(ctx context.Context, listener net.Listener, handler Handler) {
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	var group sync.WaitGroup
	defer group.Wait()
	slots := make(chan struct{}, maxClients)
	for ctx.Err() == nil {
		conn, err := listener.Accept()
		if err != nil {
			// For example, the process has too many open files.
			select {
			case <-ctx.Done():
			case <-time.After(retryDelay):
			}
			continue
		}
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			defer func() { _ = conn.Close() }()
			answer(ctx, conn, handler)
		})
	}
}

// answer reads one request and writes one response.
func answer(ctx context.Context, conn net.Conn, handler Handler) {
	if checkPeer(conn) != nil {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(sendTime))
	var request Request
	response := Response{Version: Version}
	if err := receive(conn, &request); err != nil {
		return
	}
	if request.Version != Version {
		response.Error = ErrProtocol.Error()
		_ = send(conn, response)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, unlockTime-sendTime)
	defer cancel()
	// The client sends nothing more, so this read ends when it is gone. A
	// password must not stay after the user stopped the command.
	_ = conn.SetDeadline(time.Now().Add(unlockTime))
	go func() {
		_, _ = conn.Read(make([]byte, 1))
		cancel()
	}()
	report, err := handler(ctx, request)
	response.Report = report
	if err != nil {
		response.Error = err.Error()
	}
	_ = conn.SetDeadline(time.Now().Add(sendTime))
	_ = send(conn, response)
}

// Call sends one request to the daemon of the directory. It returns
// ErrNotRunning if there is no daemon.
func Call(ctx context.Context, dir string, request Request) (status.Report, error) {
	dialer := net.Dialer{Timeout: sendTime}
	conn, err := dialer.DialContext(ctx, "unix", filepath.Join(dir, socketFile))
	if err != nil {
		return status.Report{}, fmt.Errorf("%w (%w)", ErrNotRunning, err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// The request can have the password, so check who gets it.
	if err := checkPeer(conn); err != nil {
		return status.Report{}, err
	}
	limit := sendTime
	if request.Command == Unlock {
		limit = unlockTime
	}
	_ = conn.SetDeadline(time.Now().Add(limit))
	request.Version = Version
	if err := send(conn, request); err != nil {
		return status.Report{}, err
	}
	var response Response
	if err := receive(conn, &response); err != nil {
		return status.Report{}, err
	}
	if response.Version != Version {
		return status.Report{}, ErrProtocol
	}
	if response.Error != "" {
		return response.Report, errors.New(response.Error)
	}
	return response.Report, nil
}

func send(conn io.Writer, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(data, '\n'))
	return err
}

func receive(conn io.Reader, message any) error {
	line, err := bufio.NewReader(io.LimitReader(conn, maxMessage)).ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("the connection to the daemon ended: %w", err)
	}
	return json.Unmarshal(line, message)
}

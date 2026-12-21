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

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

// Version is the version of the protocol.
const Version = 1

// Commands of the daemon.
const (
	Status = "status"
	// Sync looks for changes. It does nothing during a pause.
	Sync = "sync"
	// SyncNow does one sync, also during a pause.
	SyncNow = "sync_now"
	Pause   = "pause"
	Resume  = "resume"
	Unlock  = "unlock"
	Lock    = "lock"
	Stop    = "stop"
	// Wait answers when the report is not the report After.
	Wait      = "wait"
	Health    = "health"
	Conflicts = "conflicts"
	Resolve   = "resolve"
	Revisions = "revisions"
	Restore   = "restore"
	Others    = "others"
	Copies    = "copies"
	Leave     = "leave"
	Connect   = "connect"
)

// slow commands wait for a change, for a key derivation or for the server.
var slow = map[string]bool{
	Unlock: true, Wait: true, Conflicts: true, Resolve: true, Revisions: true,
	Restore: true, Others: true, Connect: true, Copies: true, Leave: true,
}

// DirName is the directory of the socket in the configuration directory.
const DirName = "daemon"

// Limits of the protocol.
const (
	socketFile = "daemon.sock"
	dirMode    = 0o700
	socketMode = 0o600
	maxMessage = 64 << 10
	// maxAnswer has space for many conflicts and revisions.
	maxAnswer  = 16 << 20
	maxClients = 16
	sendTime   = 5 * time.Second
	// slowTime is the limit for a slow command.
	slowTime   = 3 * time.Minute
	retryDelay = 100 * time.Millisecond
)

// Errors of the connection.
var (
	ErrNotRunning = status.ErrNotRunning
	ErrPeer       = errors.New("the other program belongs to another user")
	ErrProtocol   = errors.New("the daemon has another version, restart it")
	ErrCommand    = errors.New("unknown command")
	ErrTooLong    = errors.New("the answer of the daemon is too long")
)

// Request is one line of JSON from a client.
type Request struct {
	Version int    `json:"version"`
	Command string `json:"command"`
	// Password is only for Unlock.
	Password string `json:"password,omitempty"`
	// After is only for Wait.
	After uint64 `json:"after,omitempty"`
	// Choices are only for Resolve.
	Choices map[string]merge.Choice `json:"choices,omitempty"`
	// Revision is only for Restore.
	Revision uint64 `json:"revision,omitempty"`
	// SHA256 is the digest of the revision that the user saw.
	SHA256 string `json:"sha256,omitempty"`
	// Code registers this device, only for Connect.
	Code string `json:"code,omitempty"`
	// CAFile is a certificate of the server, only for Connect.
	CAFile string `json:"ca_file,omitempty"`
	// Hash is the hash of the certificate from a setup string, only for
	// Connect. The daemon checks it before it sends the code.
	Hash string `json:"hash,omitempty"`
	// Copy is a new copy for Copies, or with Remove, a copy to remove.
	// Only the main daemon has this command.
	Copy   string `json:"copy,omitempty"`
	Remove bool   `json:"remove,omitempty"`
	// Server and Database are the new settings, only for Connect. Empty
	// means no change there.
	Server   string `json:"server,omitempty"`
	Database string `json:"database,omitempty"`
}

// Response is one line of JSON from the daemon.
type Response struct {
	Version int    `json:"version"`
	Error   string `json:"error,omitempty"`
	// Code names the errors that a program can handle.
	Code   string        `json:"code,omitempty"`
	Report status.Report `json:"report"`
	// Number is the number of the report. Use it for Request.After.
	Number uint64         `json:"number,omitempty"`
	Health *status.Health `json:"health,omitempty"`
	// Conflicts have titles and user names, but no secret value.
	Conflicts []merge.Comparison `json:"conflicts,omitempty"`
	Revisions []vault.Revision   `json:"revisions,omitempty"`
	// Warning tells what a command could not do, for example a revoke.
	Warning string `json:"warning,omitempty"`
	// Copies are the names of the other copies on this computer.
	Copies []string `json:"copies,omitempty"`
	// Others is the number of other active devices.
	Others *int `json:"others,omitempty"`
	// Hash is the certificate that the system does not trust, with the
	// "certificate" code.
	Hash string `json:"hash,omitempty"`
}

// Check returns an error if the client cannot get the response.
func (response Response) Check() error {
	_, err := encode(response)
	return err
}

func encode(response Response) ([]byte, error) {
	data, err := json.Marshal(response)
	if err == nil && len(data) >= maxAnswer {
		err = ErrTooLong
	}
	return append(data, '\n'), err
}

// Handler runs a command. Its response has the report after the command.
type Handler func(ctx context.Context, request Request) (Response, error)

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
	if err := receive(conn, &request, maxMessage); err != nil {
		return
	}
	if request.Version != Version {
		_ = send(conn, Response{Version: Version, Error: ErrProtocol.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(ctx, slowTime-sendTime)
	defer cancel()
	// The client sends nothing more, so this read ends when it is gone. A
	// password must not stay after the user stopped the command.
	_ = conn.SetDeadline(time.Now().Add(slowTime))
	go func() {
		_, _ = conn.Read(make([]byte, 1))
		cancel()
	}()
	response, err := handler(ctx, request)
	response.Version = Version
	if err != nil {
		response.Error, response.Code = err.Error(), codeOf(err)
		var untrusted setup.Untrusted
		if errors.As(err, &untrusted) {
			response.Hash = untrusted.Hash
		}
	}
	data, err := encode(response)
	if err != nil {
		data, _ = encode(Response{Version: Version, Error: err.Error()})
	}
	_ = conn.SetDeadline(time.Now().Add(sendTime))
	_, _ = conn.Write(data)
}

// Call sends one request and returns the report of the daemon.
func Call(ctx context.Context, dir string, request Request) (status.Report, error) {
	response, err := Exchange(ctx, dir, request)
	return response.Report, err
}

// Exchange sends one request to the daemon of the directory. It returns
// ErrNotRunning if there is no daemon.
func Exchange(ctx context.Context, dir string, request Request) (Response, error) {
	dialer := net.Dialer{Timeout: sendTime}
	conn, err := dialer.DialContext(ctx, "unix", filepath.Join(dir, socketFile))
	if err != nil {
		return Response{}, fmt.Errorf("%w (%w)", ErrNotRunning, err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// The request can have the password, so check who gets it.
	if err := checkPeer(conn); err != nil {
		return Response{}, err
	}
	limit := sendTime
	if slow[request.Command] {
		limit = slowTime
	}
	_ = conn.SetDeadline(time.Now().Add(limit))
	request.Version = Version
	if err := send(conn, request); err != nil {
		return Response{}, err
	}
	var response Response
	if err := receive(conn, &response, maxAnswer); err != nil {
		return Response{}, err
	}
	if response.Version != Version {
		return Response{}, ErrProtocol
	}
	if response.Error != "" && response.Hash != "" {
		return response, setup.Untrusted{Hash: response.Hash}
	}
	if response.Error != "" {
		return response, remoteError{text: response.Error, cause: errorOf(response.Code)}
	}
	return response, nil
}

func send(conn io.Writer, message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(data, '\n'))
	return err
}

func receive(conn io.Reader, message any, limit int64) error {
	line, err := bufio.NewReader(io.LimitReader(conn, limit)).ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("the connection to the daemon ended: %w", err)
	}
	return json.Unmarshal(line, message)
}

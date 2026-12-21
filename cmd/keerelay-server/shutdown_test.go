// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// settleTime is enough for a server that does not wait to stop.
const settleTime = 50 * time.Millisecond

// TestShutdownWaitsForRequests stops the server during a request.
func TestShutdownWaitsForRequests(t *testing.T) {
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		cancel()
		<-release
		writer.WriteHeader(http.StatusNoContent)
	})}
	closing := make(chan struct{})
	server.RegisterOnShutdown(func() { close(closing) })
	stopped := make(chan error, 1)
	go func() {
		stopped <- listen(ctx, server, slog.Default(), func() error { return server.Serve(socket) })
	}()
	answer := make(chan error, 1)
	go func() {
		response, err := http.Get("http://" + socket.Addr().String())
		if err == nil {
			err = response.Body.Close()
		}
		answer <- err
	}()
	<-closing
	select {
	case err := <-stopped:
		t.Fatalf("the server stopped during a request: %v", err)
	case <-time.After(settleTime):
	}
	close(release)
	if err := <-answer; err != nil {
		t.Errorf("the request failed: %v", err)
	}
	if err := <-stopped; err != nil {
		t.Errorf("listen() error = %v", err)
	}
}

func TestListenReturnsTheStartError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := listen(ctx, &http.Server{}, slog.Default(), func() error { return errBroken })
	if !errors.Is(err, errBroken) {
		t.Fatalf("listen() error = %v", err)
	}
}

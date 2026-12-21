// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package ipc

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

func TestErrorsKeepTheirMeaning(t *testing.T) {
	for _, item := range codes {
		sent := fmt.Errorf("revision 4: %w", item.err)
		dir := serve(t, func(context.Context, Request) (Response, error) { return Response{}, sent })
		err := Client{Dir: dir}.Restore(context.Background(), 1, "aa")
		if !errors.Is(err, item.err) || err.Error() != sent.Error() {
			t.Errorf("error %v, want %v", err, sent)
		}
	}
}

// TestUntrustedKeepsItsHash sends the hash of a certificate that the
// system does not trust.
func TestUntrustedKeepsItsHash(t *testing.T) {
	sent := fmt.Errorf("connect: %w", setup.Untrusted{Hash: "AAAA-BBBB"})
	dir := serve(t, func(context.Context, Request) (Response, error) { return Response{}, sent })
	var untrusted setup.Untrusted
	err := Client{Dir: dir}.Connect(context.Background(), setup.Link{})
	if !errors.As(err, &untrusted) || untrusted.Hash != "AAAA-BBBB" || !errors.Is(err, replica.ErrCertificate) {
		t.Errorf("error %v", err)
	}
}

// record answers each request with the response and returns the requests.
func record(t *testing.T, response Response) (Client, *Request) {
	t.Helper()
	var got Request
	return Client{Dir: serve(t, func(_ context.Context, request Request) (Response, error) {
		got = request
		return response, nil
	})}, &got
}

func TestRequests(t *testing.T) {
	client, got := record(t, Response{})
	ctx := context.Background()
	for _, test := range []struct {
		want Request
		call func() error
	}{
		{Request{Command: Wait, After: 2}, func() error { _, _, err := client.Wait(ctx, 2); return err }},
		{Request{Command: Health}, func() error { _, err := client.Health(ctx); return err }},
		{Request{Command: SyncNow}, func() error { return client.Sync(ctx) }},
		{Request{Command: Pause}, func() error { return client.Pause(ctx, true) }},
		{Request{Command: Resume}, func() error { return client.Pause(ctx, false) }},
		{Request{Command: Lock}, func() error { return client.Lock(ctx) }},
		{Request{Command: Unlock, Password: "pass"}, func() error { return client.Unlock(ctx, "pass") }},
		{Request{Command: Conflicts}, func() error { _, err := client.Conflicts(ctx); return err }},
		{Request{Command: Resolve, Choices: map[string]merge.Choice{"aa": merge.ChoiceLocal}},
			func() error { return client.Resolve(ctx, "aa", merge.ChoiceLocal) }},
		{Request{Command: Revisions}, func() error { _, err := client.Revisions(ctx); return err }},
		{Request{Command: Restore, Revision: 5, SHA256: "aa"}, func() error { return client.Restore(ctx, 5, "aa") }},
		{Request{Command: Others}, func() error { _, err := client.Others(ctx); return err }},
		{Request{Command: Connect, Server: "one", Database: "two", Code: "three", CAFile: "four", Hash: "five"},
			func() error {
				return client.Connect(ctx, setup.Link{Server: "one", Database: "two", Code: "three", CAFile: "four", Hash: "five"})
			}},
	} {
		test.want.Version = Version
		if err := test.call(); err != nil || !reflect.DeepEqual(*got, test.want) {
			t.Errorf("request %+v, %v, want %+v", *got, err, test.want)
		}
	}
}

func TestResponses(t *testing.T) {
	two := 2
	want := Response{
		Version: Version, Report: status.Report{Revision: 7}, Number: 3, Health: &status.Health{Process: 9},
		// This is longer than a request can be.
		Conflicts: []merge.Comparison{{Local: merge.Version{Name: strings.Repeat("x", maxMessage)}}},
		Revisions: []vault.Revision{{Number: 7, Mine: true}}, Others: &two,
	}
	client, _ := record(t, want)
	got, err := client.send(context.Background(), Request{Command: Wait})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("response %.300v, %v", got, err)
	}
	if _, _, err := (Client{Dir: t.TempDir()}).Wait(context.Background(), 0); !errors.Is(err, status.ErrNotRunning) {
		t.Errorf("error %v without a daemon", err)
	}
}

// TestBadResponses checks that the client gets a reason, not a closed
// connection.
func TestBadResponses(t *testing.T) {
	for _, response := range []Response{
		{Conflicts: []merge.Comparison{{Local: merge.Version{Name: strings.Repeat("x", maxAnswer)}}}},
		{Report: status.Report{Checked: time.Date(20000, 1, 1, 0, 0, 0, 0, time.UTC)}},
	} {
		want := response.Check()
		client, _ := record(t, response)
		_, err := client.Health(context.Background())
		if want == nil || err == nil || err.Error() != want.Error() {
			t.Errorf("error %v, want %v", err, want)
		}
	}
}

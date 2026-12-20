// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"context"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestLimiterWindow(t *testing.T) {
	now := time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	lim := newLimiter(2, time.Minute, func() time.Time { return now })
	lim.fail("a")
	if lim.blocked("a") {
		t.Fatal("blocked after 1 failure")
	}
	lim.fail("a")
	if !lim.blocked("a") || lim.blocked("b") {
		t.Fatal("the limit does not count by client")
	}
	now = now.Add(time.Minute)
	if lim.blocked("a") {
		t.Fatal("blocked after the window")
	}
	lim.fail("a")
	if lim.blocked("a") {
		t.Fatal("a new window did not start at 0")
	}
}

func TestLimiterPrune(t *testing.T) {
	now := time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	lim := newLimiter(1, time.Minute, func() time.Time { return now })
	for i := range maxClients - 1 {
		lim.fail(strconv.Itoa(i))
	}
	lim.fail("fresh")
	if len(lim.counts) != maxClients {
		t.Fatalf("counts = %d before the prune", len(lim.counts))
	}
	now = now.Add(time.Minute)
	lim.fail("new")
	if len(lim.counts) != 1 {
		t.Fatalf("counts = %d after the prune of ended windows", len(lim.counts))
	}
	for i := range maxClients - 1 {
		lim.fail(strconv.Itoa(i))
	}
	lim.fail("last")
	if len(lim.counts) != 1 {
		t.Fatalf("counts = %d after a prune of a full map", len(lim.counts))
	}
}

func TestClientOf(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.RemoteAddr = "10.0.0.5:4444"
	request.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2 ")
	if got := clientOf(request, false); got != "10.0.0.5" {
		t.Fatalf("direct client = %s", got)
	}
	if got := clientOf(request, true); got != "2.2.2.2" {
		t.Fatalf("proxied client = %s", got)
	}
	request.RemoteAddr = "pipe"
	request.Header.Del("X-Forwarded-For")
	if got := clientOf(request, true); got != "pipe" {
		t.Fatalf("client without a port = %s", got)
	}
}

func TestAcquireStopsWithTheRequest(t *testing.T) {
	api := New(Config{MaxTransfers: 1})
	request := httptest.NewRequest("GET", "/", nil)
	release, ok := api.acquire(request)
	if !ok {
		t.Fatal("acquire() refused a free slot")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := api.acquire(request.WithContext(ctx)); ok {
		t.Fatal("acquire() took a second slot")
	}
	release()
	if _, ok := api.acquire(request); !ok {
		t.Fatal("acquire() refused a released slot")
	}
}

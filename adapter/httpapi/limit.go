// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Defaults of the limits.
const (
	defaultFailures  = 20
	defaultWindow    = time.Minute
	defaultTransfers = 4
	maxClients       = 10000
	ipv6Network      = 64
	ipv6Bits         = 128
)

// limiter counts failed logins for each client address in a fixed time
// window. A client over the limit gets 429 until its window ends.
type limiter struct {
	lock   sync.Mutex
	now    func() time.Time
	limit  int
	window time.Duration
	counts map[string]*failures
}

// failures is the count of failed logins of one client in its window.
type failures struct {
	count int
	start time.Time
}

func newLimiter(limit int, window time.Duration, now func() time.Time) *limiter {
	return &limiter{now: now, limit: limit, window: window, counts: map[string]*failures{}}
}

// blocked reports if the client has too many failed logins.
func (lim *limiter) blocked(client string) bool {
	lim.lock.Lock()
	defer lim.lock.Unlock()
	entry, ok := lim.counts[client]
	return ok && lim.now().Sub(entry.start) < lim.window && entry.count >= lim.limit
}

// fail counts one failed login of the client.
func (lim *limiter) fail(client string) {
	lim.lock.Lock()
	defer lim.lock.Unlock()
	now := lim.now()
	entry, ok := lim.counts[client]
	if !ok || now.Sub(entry.start) >= lim.window {
		lim.prune(now)
		entry = &failures{start: now}
		lim.counts[client] = entry
	}
	entry.count++
}

// prune removes the ended windows, so that the map stays small. The
// caller holds the lock.
func (lim *limiter) prune(now time.Time) {
	if len(lim.counts) < maxClients {
		return
	}
	for client, entry := range lim.counts {
		if now.Sub(entry.start) >= lim.window {
			delete(lim.counts, client)
		}
	}
	if len(lim.counts) >= maxClients {
		lim.counts = map[string]*failures{}
	}
}

// network returns the /64 network of an IPv6 address, because one host
// often has all of it. It returns other addresses as they are.
func network(client string) string {
	addr := net.ParseIP(client)
	if addr == nil || addr.To4() != nil {
		return client
	}
	return addr.Mask(net.CIDRMask(ipv6Network, ipv6Bits)).String()
}

// clientOf returns the address of the client. Behind a proxy, it is the
// last X-Forwarded-For entry, which the proxy itself adds.
func clientOf(request *http.Request, behindProxy bool) string {
	if forwarded := request.Header.Get("X-Forwarded-For"); behindProxy && forwarded != "" {
		parts := strings.Split(forwarded, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		return request.RemoteAddr
	}
	return host
}

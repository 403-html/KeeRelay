// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

// Hub sends new revisions to the open event streams. It implements the
// Events port of the relay service.
type Hub struct {
	lock   sync.Mutex
	subs   map[*subscriber]bool
	closed bool
}

// subscriber is one open event stream. The channel holds only the
// newest revision, because a device needs only the latest one.
type subscriber struct {
	device string
	revs   chan vault.Revision
	done   chan struct{}
}

// NewHub returns a hub without streams.
func NewHub() *Hub {
	return &Hub{subs: map[*subscriber]bool{}}
}

// Publish sends a revision to each stream. It never blocks.
func (hub *Hub) Publish(rev vault.Revision) {
	hub.lock.Lock()
	defer hub.lock.Unlock()
	for sub := range hub.subs {
		select {
		case <-sub.revs:
		default:
		}
		sub.revs <- rev
	}
}

// Drop closes the streams of a device, for example after a revoke.
func (hub *Hub) Drop(device string) {
	hub.lock.Lock()
	defer hub.lock.Unlock()
	for sub := range hub.subs {
		if sub.device == device {
			hub.remove(sub)
		}
	}
}

// Close closes all streams and refuses new streams. Call it at shutdown.
func (hub *Hub) Close() {
	hub.lock.Lock()
	defer hub.lock.Unlock()
	hub.closed = true
	for sub := range hub.subs {
		hub.remove(sub)
	}
}

func (hub *Hub) subscribe(device string) (*subscriber, bool) {
	hub.lock.Lock()
	defer hub.lock.Unlock()
	sub := &subscriber{device: device, revs: make(chan vault.Revision, 1), done: make(chan struct{})}
	if hub.closed {
		return sub, false
	}
	hub.subs[sub] = true
	return sub, true
}

func (hub *Hub) unsubscribe(sub *subscriber) {
	hub.lock.Lock()
	defer hub.lock.Unlock()
	hub.remove(sub)
}

// remove closes a stream once. The caller holds the lock.
func (hub *Hub) remove(sub *subscriber) {
	if hub.subs[sub] {
		delete(hub.subs, sub)
		close(sub.done)
	}
}

// events streams new revisions as Server-Sent Events. The first event
// is the latest revision, so a reconnected device misses nothing.
func (api *API) events(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	sub, ok := api.config.Hub.subscribe(device.DeviceID)
	if !ok {
		writeError(writer, http.StatusServiceUnavailable, "the server is shutting down")
		return
	}
	defer api.config.Hub.unsubscribe(sub)
	// A revoke between the first check and subscribe misses this stream.
	if _, err := api.config.Vault.Authenticate(bearer(request)); err != nil {
		api.fail(writer, request, err)
		return
	}
	stream := http.NewResponseController(writer)
	if err := noDeadlines(stream); err != nil {
		return
	}
	header := writer.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no")
	writer.WriteHeader(http.StatusOK)
	if rev, err := api.config.Vault.Latest(); err == nil {
		sendEvent(writer, rev, device.DeviceID)
	}
	api.stream(writer, request, stream, sub)
}

func (api *API) stream(writer http.ResponseWriter, request *http.Request, stream *http.ResponseController, sub *subscriber) {
	ticker := time.NewTicker(api.config.KeepAlive)
	defer ticker.Stop()
	for {
		if stream.Flush() != nil {
			return
		}
		select {
		case <-request.Context().Done():
			return
		case <-sub.done:
			return
		case rev := <-sub.revs:
			sendEvent(writer, rev, sub.device)
		case <-ticker.C:
			_, _ = fmt.Fprint(writer, ": keep-alive\n\n")
		}
	}
}

// noDeadlines lets an event stream stay open longer than the timeouts
// of the server. A writer without deadlines is not an error.
func noDeadlines(stream *http.ResponseController) error {
	for _, set := range []func(time.Time) error{stream.SetReadDeadline, stream.SetWriteDeadline} {
		if err := set(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	return nil
}

func sendEvent(writer http.ResponseWriter, rev vault.Revision, viewer string) {
	data, _ := json.Marshal(revisionBody(rev, viewer))
	_, _ = fmt.Fprintf(writer, "id: %d\nevent: revision\ndata: %s\n\n", rev.Number, data)
}

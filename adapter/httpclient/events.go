// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/403-html/keerelay/core/replica"
)

// Limits of the event stream. The server sends a comment every 25
// seconds, so a longer silence means that the connection is dead.
const (
	streamSilence = 75 * time.Second
	maxEventLine  = 64 << 10
)

// errSilent ends a stream without data.
var errSilent = errors.New("the event stream is silent")

// Watch opens the event stream. It calls notify with 0 when the stream is
// open, and with the number of each new revision. It always returns an
// error, because the stream has no planned end.
func (client *Client) Watch(ctx context.Context, notify func(number uint64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// The limit also counts for the headers and for the body of an error.
	silence := time.AfterFunc(client.silence, func() { cancel(errSilent) })
	defer silence.Stop()
	err := client.stream(ctx, func() { silence.Reset(client.silence) }, notify)
	cause := context.Cause(ctx)
	if errors.Is(cause, errSilent) {
		return fmt.Errorf("%w: %w", replica.ErrUnavailable, cause)
	}
	if cause != nil {
		return cause
	}
	return err
}

func (client *Client) stream(ctx context.Context, alive func(), notify func(uint64)) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.base+"/v1/events", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("Accept", "text/event-stream")
	// The stream stays open, so it must not have the request timeout.
	endless := *client.http
	endless.Timeout = 0
	response, err := endless.Do(request)
	if err != nil {
		return transportError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, maxEventLine))
		return statusError(response.StatusCode, body)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		return fmt.Errorf("%w: not an event stream", ErrResponse)
	}
	alive()
	notify(0)
	err = readEvents(response.Body, alive, notify)
	return fmt.Errorf("%w: the event stream ended: %w", replica.ErrUnavailable, err)
}

// readEvents reads the revision number of each event from its ID. The
// daemon asks the server again, so it does not use the event data.
func readEvents(body io.Reader, alive func(), notify func(uint64)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(nil, maxEventLine)
	var number uint64
	for scanner.Scan() {
		alive()
		line := scanner.Text()
		if text, ok := strings.CutPrefix(line, "id:"); ok {
			// A bad number becomes 0. The daemon then asks the server.
			number, _ = strconv.ParseUint(strings.TrimSpace(text), 10, 64)
		}
		if strings.HasPrefix(line, "data:") {
			notify(number)
		}
	}
	if scanner.Err() != nil {
		return scanner.Err()
	}
	return io.EOF
}

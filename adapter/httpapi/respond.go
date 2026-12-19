// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

// statusOf maps the errors of the vault rules to HTTP status codes.
var statusOf = []struct {
	err    error
	status int
}{
	{vault.ErrUnauthorized, http.StatusUnauthorized},
	{vault.ErrNotFound, http.StatusNotFound},
	{vault.ErrStale, http.StatusPreconditionFailed},
	{vault.ErrNoPrecondition, http.StatusPreconditionRequired},
	{vault.ErrBadDigest, http.StatusBadRequest},
	{vault.ErrBadRequest, http.StatusBadRequest},
	{vault.ErrDigest, http.StatusUnprocessableEntity},
	{vault.ErrFull, http.StatusInsufficientStorage},
}

// fail writes an error response. An unknown error is a server error.
// Its text goes to the log only, because it can name server paths.
func (api *API) fail(writer http.ResponseWriter, request *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(writer, http.StatusRequestEntityTooLarge, "the KDBX file is too large")
		return
	}
	for _, item := range statusOf {
		if errors.Is(err, item.err) {
			if item.status == http.StatusUnauthorized {
				writer.Header().Set("WWW-Authenticate", `Bearer realm="keerelay"`)
			}
			writeError(writer, item.status, err.Error())
			return
		}
	}
	api.config.Logger.LogAttrs(request.Context(), slog.LevelError, "request failed",
		slog.String("route", request.Pattern), slog.String("error", err.Error()))
	writeError(writer, http.StatusInternalServerError, "internal server error")
}

func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

// revisionJSON is a revision in a response, with its ETag. It does not
// name the uploader. Mine tells the device that it made the revision.
type revisionJSON struct {
	Number       uint64    `json:"revision"`
	ETag         string    `json:"etag"`
	SHA256       string    `json:"sha256"`
	Size         int64     `json:"size"`
	Created      time.Time `json:"created"`
	Parent       uint64    `json:"parent"`
	RestoredFrom uint64    `json:"restored_from,omitempty"`
	Mine         bool      `json:"mine"`
}

func revisionBody(rev vault.Revision, viewer string) revisionJSON {
	return revisionJSON{
		Number: rev.Number, ETag: rev.ETag(), SHA256: rev.SHA256, Size: rev.Size,
		Created: rev.Created, Parent: rev.Parent, RestoredFrom: rev.RestoredFrom,
		Mine: rev.Device == viewer,
	}
}

// deviceJSON is a device in a response, without its token digest.
type deviceJSON struct {
	DeviceID string     `json:"id"`
	Name     string     `json:"name"`
	Created  time.Time  `json:"created"`
	Revoked  *time.Time `json:"revoked,omitempty"`
	Base     uint64     `json:"base"`
}

func deviceBody(device vault.Device) deviceJSON {
	return deviceJSON{
		DeviceID: device.DeviceID, Name: device.Name, Created: device.Created,
		Revoked: device.Revoked, Base: device.Base,
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package httpapi is the REST API of the sync server, with Server-Sent
// Events for new revisions. It never logs tokens or vault data.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

// Vault is the port of the use cases that the API calls.
// The relay service implements it.
type Vault interface {
	Admin(token string) error
	Authenticate(token string) (vault.Device, error)
	Register(name string) (vault.Device, string, error)
	Devices() []vault.Device
	Revoke(id string) error
	SetBase(device string, number uint64) error
	Latest() (vault.Revision, error)
	Revisions() []vault.Revision
	Revision(number uint64) (vault.Revision, error)
	Download(number uint64) (vault.Revision, []byte, error)
	Upload(upload vault.Upload) (vault.Revision, error)
	Restore(device string, number uint64, pre vault.Preconditions) (vault.Revision, error)
}

// Config is the configuration of the API.
type Config struct {
	Vault  Vault
	Hub    *Hub
	Logger *slog.Logger
	// MaxUpload is the largest KDBX file that the API accepts, in bytes.
	MaxUpload int64
	// KeepAlive is the time between SSE comments that keep a stream open.
	KeepAlive time.Duration
}

// API serves the HTTP requests.
type API struct {
	config Config
	mux    *http.ServeMux
}

// New returns the API with all routes.
func New(config Config) *API {
	api := &API{config: config, mux: http.NewServeMux()}
	routes := map[string]http.HandlerFunc{
		"GET /healthz":                        api.health,
		"GET /v1/vault":                       api.device(api.latest),
		"GET /v1/vault/kdbx":                  api.device(api.downloadLatest),
		"PUT /v1/vault/kdbx":                  api.device(api.upload),
		"GET /v1/revisions":                   api.device(api.revisions),
		"GET /v1/revisions/{number}":          api.device(api.revision),
		"GET /v1/revisions/{number}/kdbx":     api.device(api.download),
		"POST /v1/revisions/{number}/restore": api.device(api.restore),
		"GET /v1/device":                      api.device(api.self),
		"PUT /v1/device/base":                 api.device(api.setBase),
		"GET /v1/events":                      api.device(api.events),
		"GET /v1/devices":                     api.admin(api.listDevices),
		"POST /v1/devices":                    api.admin(api.register),
		"DELETE /v1/devices/{id}":             api.admin(api.revoke),
	}
	for pattern, handler := range routes {
		api.mux.Handle(pattern, handler)
	}
	return api
}

// ServeHTTP logs each request with its route, status and duration.
func (api *API) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	start := time.Now()
	_, route := api.mux.Handler(request)
	info := &requestInfo{}
	recorder := &statusRecorder{ResponseWriter: writer, status: http.StatusOK}
	api.mux.ServeHTTP(recorder, request.WithContext(withInfo(request.Context(), info)))
	api.config.Logger.LogAttrs(request.Context(), slog.LevelInfo, "request",
		slog.String("method", request.Method),
		slog.String("route", route),
		slog.Int("status", recorder.status),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		slog.String("device", info.device),
	)
}

func (api *API) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

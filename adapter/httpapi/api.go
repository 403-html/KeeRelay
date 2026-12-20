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
	Authenticate(token string) (vault.Device, error)
	// Pair counts the tries of each client network.
	Pair(code, name, client string) (vault.Device, string, error)
	// Others returns the number of other active devices.
	Others(id string) int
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
	// MaxTransfers is the most uploads and downloads that run at once.
	MaxTransfers int
	// MaxFailures failed logins in FailWindow block a client address.
	MaxFailures int
	FailWindow  time.Duration
	// BehindProxy takes the client address from X-Forwarded-For.
	BehindProxy bool
	// Now is for tests. Nil uses the clock.
	Now func() time.Time
}

// API serves the HTTP requests.
type API struct {
	config    Config
	mux       *http.ServeMux
	limiter   *limiter
	transfers chan struct{}
}

// New returns the API with all routes. A zero limit takes its default.
func New(config Config) *API {
	config = withDefaults(config)
	api := &API{
		config: config, mux: http.NewServeMux(),
		limiter:   newLimiter(config.MaxFailures, config.FailWindow, config.Now),
		transfers: make(chan struct{}, config.MaxTransfers),
	}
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
		"DELETE /v1/device":                   api.device(api.leave),
		"PUT /v1/device/base":                 api.device(api.setBase),
		"GET /v1/events":                      api.device(api.events),
		"POST /v1/devices":                    api.register,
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

func withDefaults(config Config) Config {
	if config.MaxTransfers <= 0 {
		config.MaxTransfers = defaultTransfers
	}
	if config.MaxFailures <= 0 {
		config.MaxFailures = defaultFailures
	}
	if config.FailWindow <= 0 {
		config.FailWindow = defaultWindow
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return config
}

func (api *API) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

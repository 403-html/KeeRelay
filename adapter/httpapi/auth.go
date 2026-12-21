// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/core/vault"
)

// deviceHandler handles a request of an authenticated device.
type deviceHandler func(http.ResponseWriter, *http.Request, vault.Device)

// device lets only a request with an active device token through. A good
// token always works, also if the client address has failed logins.
func (api *API) device(next deviceHandler) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		info := infoOf(request)
		device, err := api.config.Vault.Authenticate(bearer(request))
		if err != nil {
			if !api.refuse(writer, request) {
				api.failLogin(writer, request, err)
			}
			return
		}
		info.device = device.DeviceID
		next(writer, request, device)
	}
}

// refuse answers 429 to a client with too many failed logins.
func (api *API) refuse(writer http.ResponseWriter, request *http.Request) bool {
	if !api.limiter.blocked(clientOf(request, api.config.BehindProxy)) {
		return false
	}
	writer.Header().Set("Retry-After", strconv.Itoa(int(api.config.FailWindow.Seconds())))
	writeError(writer, http.StatusTooManyRequests, "too many failed logins")
	return true
}

func (api *API) failLogin(writer http.ResponseWriter, request *http.Request, err error) {
	api.limiter.fail(clientOf(request, api.config.BehindProxy))
	api.fail(writer, request, err)
}

// bearer returns the token of an "Authorization: Bearer" header.
func bearer(request *http.Request) string {
	scheme, token, ok := strings.Cut(request.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

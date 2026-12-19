// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"net/http"
	"strings"

	"github.com/403-html/keerelay/core/vault"
)

// deviceHandler handles a request of an authenticated device.
type deviceHandler func(http.ResponseWriter, *http.Request, vault.Device)

// device lets only a request with an active device token through.
func (api *API) device(next deviceHandler) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		info := infoOf(request)
		device, err := api.config.Vault.Authenticate(bearer(request))
		if err != nil {
			api.fail(writer, request, err)
			return
		}
		info.device = device.DeviceID
		next(writer, request, device)
	}
}

// admin lets only a request with the admin token through.
func (api *API) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		info := infoOf(request)
		if err := api.config.Vault.Admin(bearer(request)); err != nil {
			api.fail(writer, request, err)
			return
		}
		info.device = "admin"
		next(writer, request)
	}
}

// bearer returns the token of an "Authorization: Bearer" header.
func bearer(request *http.Request) string {
	scheme, token, ok := strings.Cut(request.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

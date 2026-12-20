// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"errors"
	"net/http"

	"github.com/403-html/keerelay/core/vault"
)

// registerJSON is the body of POST /v1/devices.
type registerJSON struct {
	Name string `json:"name"`
}

// registeredJSON is the response of POST /v1/devices. It is the only
// response that has the device token.
type registeredJSON struct {
	deviceJSON
	Token string `json:"token"`
}

// register adds a device with a code in place of a token. A text that is
// not a code uses no try of the code.
func (api *API) register(writer http.ResponseWriter, request *http.Request) {
	if api.refuse(writer, request) {
		return
	}
	code, ok := vault.ParseCode(bearer(request))
	if !ok {
		api.failLogin(writer, request, vault.ErrUnauthorized)
		return
	}
	api.addDevice(writer, request, func(name string) (vault.Device, string, error) {
		return api.config.Vault.Pair(code, name, network(clientOf(request, api.config.BehindProxy)))
	})
}

func (api *API) addDevice(writer http.ResponseWriter, request *http.Request, add func(name string) (vault.Device, string, error)) {
	var body registerJSON
	if err := readJSON(writer, request, &body); err != nil {
		api.fail(writer, request, err)
		return
	}
	device, token, err := add(body.Name)
	if errors.Is(err, vault.ErrUnauthorized) {
		api.failLogin(writer, request, err)
		return
	}
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, registeredJSON{deviceJSON: deviceBody(device), Token: token})
}

// leave revokes the device that asks.
func (api *API) leave(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	api.drop(writer, request, device.DeviceID)
}

func (api *API) drop(writer http.ResponseWriter, request *http.Request, id string) {
	if err := api.config.Vault.Revoke(id); err != nil {
		api.fail(writer, request, err)
		return
	}
	api.config.Hub.Drop(id)
	writer.WriteHeader(http.StatusNoContent)
}

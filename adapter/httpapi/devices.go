// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"net/http"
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

func (api *API) register(writer http.ResponseWriter, request *http.Request) {
	var body registerJSON
	if err := readJSON(writer, request, &body); err != nil {
		api.fail(writer, request, err)
		return
	}
	device, token, err := api.config.Vault.Register(body.Name)
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, registeredJSON{deviceJSON: deviceBody(device), Token: token})
}

func (api *API) listDevices(writer http.ResponseWriter, _ *http.Request) {
	devices := api.config.Vault.Devices()
	body := make([]deviceJSON, len(devices))
	for i, device := range devices {
		body[i] = deviceBody(device)
	}
	writeJSON(writer, http.StatusOK, map[string]any{"devices": body})
}

// revoke revokes a device and closes its event streams.
func (api *API) revoke(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if err := api.config.Vault.Revoke(id); err != nil {
		api.fail(writer, request, err)
		return
	}
	api.config.Hub.Drop(id)
	writer.WriteHeader(http.StatusNoContent)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/403-html/keerelay/core/vault"
)

// Header names of the API.
const (
	headerDigest   = "Content-Digest"
	headerRevision = "KeeRelay-Revision"
	decimalBase    = 10
	numberBits     = 64
	maxJSONBody    = 4096
)

func (api *API) latest(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	rev, err := api.config.Vault.Latest()
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	writer.Header().Set("ETag", rev.ETag())
	writeJSON(writer, http.StatusOK, revisionBody(rev, device.DeviceID))
}

func (api *API) downloadLatest(writer http.ResponseWriter, request *http.Request, _ vault.Device) {
	rev, err := api.config.Vault.Latest()
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	api.sendFile(writer, request, rev.Number)
}

func (api *API) download(writer http.ResponseWriter, request *http.Request, _ vault.Device) {
	number, err := pathNumber(request)
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	api.sendFile(writer, request, number)
}

// sendFile sends the data of a revision with its ETag and digest.
// A matching If-None-Match gets 304 Not Modified.
func (api *API) sendFile(writer http.ResponseWriter, request *http.Request, number uint64) {
	if _, err := api.config.Vault.Revision(number); err != nil {
		api.fail(writer, request, err)
		return
	}
	if vault.MatchETag(request.Header.Get("If-None-Match"), vault.ETag(number)) {
		writer.Header().Set("ETag", vault.ETag(number))
		writer.WriteHeader(http.StatusNotModified)
		return
	}
	release, ok := api.acquire(request)
	if !ok {
		return
	}
	defer release()
	rev, data, err := api.config.Vault.Download(number)
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	header := writer.Header()
	header.Set("Content-Type", "application/octet-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("ETag", rev.ETag())
	header.Set(headerDigest, vault.FormatDigest(rev.SHA256))
	header.Set(headerRevision, strconv.FormatUint(rev.Number, decimalBase))
	header.Set("Content-Length", strconv.Itoa(len(data)))
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(data)
}

func (api *API) upload(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	release, ok := api.acquire(request)
	if !ok {
		return
	}
	defer release()
	data, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, api.config.MaxUpload))
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	rev, err := api.config.Vault.Upload(vault.Upload{
		Device: device.DeviceID, Preconditions: preconditions(request),
		Digest: request.Header.Get(headerDigest), Data: data,
	})
	api.created(writer, request, rev, device, err)
}

func (api *API) restore(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	number, err := pathNumber(request)
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	rev, err := api.config.Vault.Restore(device.DeviceID, number, preconditions(request))
	api.created(writer, request, rev, device, err)
}

func (api *API) created(writer http.ResponseWriter, request *http.Request, rev vault.Revision, device vault.Device, err error) {
	if err != nil {
		api.fail(writer, request, err)
		return
	}
	writer.Header().Set("ETag", rev.ETag())
	writer.Header().Set("Location", fmt.Sprintf("/v1/revisions/%d", rev.Number))
	writeJSON(writer, http.StatusCreated, revisionBody(rev, device.DeviceID))
}

func (api *API) revisions(writer http.ResponseWriter, _ *http.Request, device vault.Device) {
	revs := api.config.Vault.Revisions()
	body := make([]revisionJSON, len(revs))
	for i, rev := range revs {
		body[i] = revisionBody(rev, device.DeviceID)
	}
	writeJSON(writer, http.StatusOK, map[string]any{"revisions": body})
}

func (api *API) revision(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	number, err := pathNumber(request)
	if err == nil {
		var rev vault.Revision
		if rev, err = api.config.Vault.Revision(number); err == nil {
			writeJSON(writer, http.StatusOK, revisionBody(rev, device.DeviceID))
			return
		}
	}
	api.fail(writer, request, err)
}

// selfJSON is the device that asks, with the number of other active
// devices. A device does not get the names of other devices.
type selfJSON struct {
	deviceJSON
	Others int `json:"others"`
}

func (api *API) self(writer http.ResponseWriter, _ *http.Request, device vault.Device) {
	writeJSON(writer, http.StatusOK, selfJSON{deviceBody(device), api.config.Vault.Others(device.DeviceID)})
}

// baseJSON is the body of PUT /v1/device/base.
type baseJSON struct {
	Revision uint64 `json:"revision"`
}

func (api *API) setBase(writer http.ResponseWriter, request *http.Request, device vault.Device) {
	var body baseJSON
	if err := readJSON(writer, request, &body); err != nil {
		api.fail(writer, request, err)
		return
	}
	if err := api.config.Vault.SetBase(device.DeviceID, body.Revision); err != nil {
		api.fail(writer, request, err)
		return
	}
	device.Base = body.Revision
	writeJSON(writer, http.StatusOK, deviceBody(device))
}

func preconditions(request *http.Request) vault.Preconditions {
	return vault.Preconditions{
		IfMatch:     request.Header.Get("If-Match"),
		IfNoneMatch: request.Header.Get("If-None-Match"),
	}
}

func pathNumber(request *http.Request) (uint64, error) {
	number, err := strconv.ParseUint(request.PathValue("number"), decimalBase, numberBits)
	if err != nil || number == 0 {
		return 0, fmt.Errorf("%w: a revision number is a positive integer", vault.ErrBadRequest)
	}
	return number, nil
}

func readJSON(writer http.ResponseWriter, request *http.Request, value any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxJSONBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("%w: the JSON body is not valid", vault.ErrBadRequest)
	}
	return nil
}

// acquire waits for a free transfer slot. Each transfer holds a whole
// KDBX file in memory, so the slots limit the memory use.
func (api *API) acquire(request *http.Request) (func(), bool) {
	select {
	case api.transfers <- struct{}{}:
		return func() { <-api.transfers }, true
	case <-request.Context().Done():
		return nil, false
	}
}

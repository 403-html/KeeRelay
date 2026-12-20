// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"

	"github.com/403-html/keerelay/core/vault"
)

// deviceID is the format of a device ID. The ID goes to the terminal and
// to the credential store, so it must not have other characters.
var deviceID = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

// Latest returns the latest revision, or vault.ErrNotFound if the vault
// is empty.
func (client *Client) Latest(ctx context.Context) (vault.Revision, error) {
	var rev vault.Revision
	err := client.json(ctx, call{method: http.MethodGet, path: "/v1/vault", token: client.token}, &rev)
	if err != nil {
		return vault.Revision{}, err
	}
	return rev, checkRevision(rev)
}

// Revisions returns all revisions on the server.
func (client *Client) Revisions(ctx context.Context) ([]vault.Revision, error) {
	var body struct {
		Revisions []vault.Revision `json:"revisions"`
	}
	err := client.json(ctx, call{method: http.MethodGet, path: "/v1/revisions", token: client.token}, &body)
	return body.Revisions, err
}

// Download returns the data of a revision. It checks the data against
// the Content-Digest header.
func (client *Client) Download(ctx context.Context, number uint64) ([]byte, error) {
	data, header, err := client.send(ctx, call{
		method: http.MethodGet, path: fmt.Sprintf("/v1/revisions/%d/kdbx", number),
		token: client.token, limit: maxDatabase,
	})
	if err != nil {
		return nil, err
	}
	sum, err := vault.ParseDigest(header.Get("Content-Digest"))
	if err != nil || header.Get("ETag") != vault.ETag(number) {
		return nil, fmt.Errorf("%w: bad digest or ETag header", ErrResponse)
	}
	if vault.Sum(data) != sum {
		return nil, vault.ErrDigest
	}
	return data, nil
}

// Upload sends a new revision with its preconditions and its digest.
func (client *Client) Upload(ctx context.Context, upload vault.Upload) (vault.Revision, error) {
	if len(upload.Data) > maxDatabase {
		return vault.Revision{}, ErrTooLarge
	}
	header := map[string]string{
		"Content-Digest": upload.Digest, "Content-Type": "application/octet-stream",
	}
	if upload.Preconditions.IfMatch != "" {
		header["If-Match"] = upload.Preconditions.IfMatch
	}
	if upload.Preconditions.IfNoneMatch != "" {
		header["If-None-Match"] = upload.Preconditions.IfNoneMatch
	}
	var rev vault.Revision
	err := client.json(ctx, call{
		method: http.MethodPut, path: "/v1/vault/kdbx", token: client.token,
		header: header, body: upload.Data,
	}, &rev)
	if err != nil {
		return vault.Revision{}, err
	}
	return rev, checkRevision(rev)
}

// Restore copies the data of an old revision to a new revision.
func (client *Client) Restore(ctx context.Context, number uint64, pre vault.Preconditions) (vault.Revision, error) {
	var rev vault.Revision
	err := client.json(ctx, call{
		method: http.MethodPost, path: fmt.Sprintf("/v1/revisions/%d/restore", number),
		token: client.token, header: map[string]string{"If-Match": pre.IfMatch},
	}, &rev)
	if err != nil {
		return vault.Revision{}, err
	}
	return rev, checkRevision(rev)
}

// Acknowledge records the merge base of this device on the server.
func (client *Client) Acknowledge(ctx context.Context, number uint64) error {
	body, err := json.Marshal(map[string]uint64{"revision": number})
	if err != nil {
		return err
	}
	return client.json(ctx, call{
		method: http.MethodPut, path: "/v1/device/base", token: client.token, body: body,
	}, nil)
}

// Register makes a new device with the admin token.
func (client *Client) Register(ctx context.Context, adminToken, name string) (vault.Device, string, error) {
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return vault.Device{}, "", err
	}
	var device struct {
		vault.Device
		Token string `json:"token"`
	}
	err = client.json(ctx, call{
		method: http.MethodPost, path: "/v1/devices", token: adminToken, body: body,
	}, &device)
	if err == nil && (!deviceID.MatchString(device.DeviceID) || device.Token == "") {
		err = ErrResponse
	}
	return device.Device, device.Token, err
}

// Devices returns all devices with the admin token.
func (client *Client) Devices(ctx context.Context, adminToken string) ([]vault.Device, error) {
	var body struct {
		Devices []vault.Device `json:"devices"`
	}
	err := client.json(ctx, call{method: http.MethodGet, path: "/v1/devices", token: adminToken}, &body)
	if err != nil {
		return nil, err
	}
	for _, device := range body.Devices {
		if !deviceID.MatchString(device.DeviceID) {
			return nil, fmt.Errorf("%w: bad device ID", ErrResponse)
		}
	}
	return body.Devices, nil
}

// Revoke revokes a device with the admin token.
func (client *Client) Revoke(ctx context.Context, adminToken, device string) error {
	return client.json(ctx, call{
		method: http.MethodDelete, path: "/v1/devices/" + url.PathEscape(device), token: adminToken,
	}, nil)
}

// Self returns the device that the token belongs to.
func (client *Client) Self(ctx context.Context, token string) (vault.Device, error) {
	var device vault.Device
	err := client.json(ctx, call{method: http.MethodGet, path: "/v1/device", token: token}, &device)
	if err == nil && !deviceID.MatchString(device.DeviceID) {
		err = ErrResponse
	}
	return device, err
}

func checkRevision(rev vault.Revision) error {
	if rev.Number == 0 || vault.FormatDigest(rev.SHA256) == "" {
		return fmt.Errorf("%w: bad revision", ErrResponse)
	}
	return nil
}

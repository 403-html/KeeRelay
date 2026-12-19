// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/403-html/keerelay/core/vault"
)

// Sizes of the random device values, in bytes.
const (
	idBytes    = 8
	tokenBytes = 32
	maxNameLen = 64
)

// Admin returns vault.ErrUnauthorized if token is not the admin token.
func (service *Service) Admin(token string) error {
	admin := service.config.AdminToken
	if admin == "" || subtle.ConstantTimeCompare([]byte(token), []byte(admin)) != 1 {
		return vault.ErrUnauthorized
	}
	return nil
}

// Authenticate returns the active device with the token.
func (service *Service) Authenticate(token string) (vault.Device, error) {
	hash := hashToken(token)
	service.devLock.RLock()
	defer service.devLock.RUnlock()
	for _, device := range service.devList {
		match := subtle.ConstantTimeCompare([]byte(hash), []byte(device.TokenHash)) == 1
		if match && device.Active() {
			return device, nil
		}
	}
	return vault.Device{}, vault.ErrUnauthorized
}

// Register adds a device and returns it with its token. The server
// keeps only the digest of the token, so it cannot show it again.
func (service *Service) Register(name string) (vault.Device, string, error) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		return vault.Device{}, "", fmt.Errorf("%w: a device name has 1 to %d letters", vault.ErrBadRequest, maxNameLen)
	}
	id, err := service.random(idBytes, hex.EncodeToString)
	if err != nil {
		return vault.Device{}, "", err
	}
	token, err := service.random(tokenBytes, base64.RawURLEncoding.EncodeToString)
	if err != nil {
		return vault.Device{}, "", err
	}
	device := vault.Device{DeviceID: id, Name: name, TokenHash: hashToken(token), Created: service.config.Now().UTC()}
	service.devLock.Lock()
	defer service.devLock.Unlock()
	if err := service.saveDevices(append(slices.Clone(service.devList), device)); err != nil {
		return vault.Device{}, "", err
	}
	return device, token, nil
}

// Devices returns all registered devices, also the revoked devices.
func (service *Service) Devices() []vault.Device {
	service.devLock.RLock()
	defer service.devLock.RUnlock()
	return slices.Clone(service.devList)
}

// Revoke revokes a device. The device token stops working at once.
func (service *Service) Revoke(id string) error {
	return service.updateDevice(id, func(device *vault.Device) {
		if device.Active() {
			now := service.config.Now().UTC()
			device.Revoked = &now
		}
	})
}

// SetBase records the revision that a device synced last. Retention
// keeps it as the merge base of the device.
func (service *Service) SetBase(device string, number uint64) error {
	service.revLock.RLock()
	defer service.revLock.RUnlock()
	if _, err := vault.Find(service.revList, number); err != nil {
		return err
	}
	return service.setBase(device, number)
}

func (service *Service) setBase(id string, number uint64) error {
	return service.updateDevice(id, func(device *vault.Device) { device.Base = number })
}

// updateDevice changes one device and saves the list. It takes devLock.
func (service *Service) updateDevice(id string, update func(*vault.Device)) error {
	service.devLock.Lock()
	defer service.devLock.Unlock()
	devices := slices.Clone(service.devList)
	index := slices.IndexFunc(devices, func(device vault.Device) bool { return device.DeviceID == id })
	if index < 0 {
		return vault.ErrNotFound
	}
	update(&devices[index])
	return service.saveDevices(devices)
}

func (service *Service) saveDevices(devices []vault.Device) error {
	if err := service.devices.Save(devices); err != nil {
		return err
	}
	service.devList = devices
	return nil
}

func (service *Service) random(size int, encode func([]byte) string) (string, error) {
	raw := make([]byte, size)
	if _, err := io.ReadFull(service.config.Random, raw); err != nil {
		return "", err
	}
	return encode(raw), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validName(name string) bool {
	if name == "" || len([]rune(name)) > maxNameLen {
		return false
	}
	return !strings.ContainsFunc(name, hiddenRune)
}

// hiddenRune reports control and format characters, for example U+200B
// and bidi marks. They can make two names look the same.
func hiddenRune(char rune) bool {
	return unicode.IsControl(char) || unicode.Is(unicode.Cf, char)
}

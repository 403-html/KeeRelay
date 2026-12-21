// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/403-html/keerelay/core/vault"
)

// Limits of a code. A code has few digits, so few tries protect it.
const (
	codeTime = 20 * time.Minute
	// codeTries is for each client, codeTotal for all clients together.
	codeTries = 5
	codeTotal = 30
	// codeCount is the number of different codes.
	codeCount = 1_000_000
)

// pairing is the one open code. It is only in memory.
type pairing struct {
	digits  string
	expires time.Time
	tries   map[string]int
	total   int
}

func (open *pairing) code() vault.Code {
	return vault.Code{Text: vault.FormatCode(open.digits), Expires: open.expires.UTC()}
}

// NewCode makes a code for one new device. Only the owner of the server
// asks for it. While a code is open, NewCode returns the same code, so
// more requests give no more guesses.
func (service *Service) NewCode() (vault.Code, error) {
	service.devLock.Lock()
	defer service.devLock.Unlock()
	if service.usable(service.pairing) {
		return service.pairing.code(), nil
	}
	number, err := rand.Int(service.config.Random, big.NewInt(codeCount))
	if err != nil {
		return vault.Code{}, err
	}
	service.pairing = &pairing{
		digits:  fmt.Sprintf("%0*d", vault.CodeDigits, number),
		expires: service.config.Now().Add(codeTime), tries: map[string]int{},
	}
	service.config.Logger.Info("code made")
	return service.pairing.code(), nil
}

// Pair registers a device with a code. The code then stops working. The
// client is the network of the request, for its count of tries.
func (service *Service) Pair(code, name, client string) (vault.Device, string, error) {
	// A bad name uses no try, so the answer does not tell if the code is
	// right.
	name, err := checkName(name)
	if err != nil {
		return vault.Device{}, "", err
	}
	service.devLock.Lock()
	defer service.devLock.Unlock()
	if !service.guess(code, client) {
		return vault.Device{}, "", vault.ErrUnauthorized
	}
	device, token, err := service.add(name)
	if err == nil {
		service.pairing = nil
		service.config.Logger.Info("device added", slog.String("device", device.DeviceID))
	}
	return device, token, err
}

// usable reports if a code can still add a device. The caller holds
// devLock.
func (service *Service) usable(open *pairing) bool {
	return open != nil && open.total < codeTotal && service.config.Now().Before(open.expires)
}

// guess counts each try. The caller holds devLock.
func (service *Service) guess(code, client string) bool {
	open := service.pairing
	if !service.usable(open) || open.tries[client] >= codeTries {
		return false
	}
	open.tries[client]++
	open.total++
	digits, _ := vault.ParseCode(code)
	if subtle.ConstantTimeCompare([]byte(digits), []byte(open.digits)) == 1 {
		return true
	}
	if open.total >= codeTotal {
		service.config.Logger.Warn("a code stopped after too many wrong tries")
	}
	return false
}

// checkName returns the name without spaces at its ends.
func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		return "", fmt.Errorf("%w: a device name has 1 to %d letters", vault.ErrBadRequest, maxNameLen)
	}
	return name, nil
}

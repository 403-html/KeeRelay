// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package relay has the use cases of the sync server. The server stores
// encrypted KDBX revisions and never reads their content.
package relay

import (
	"cmp"
	"crypto/rand"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/retention"
	"github.com/403-html/keerelay/core/vault"
)

// Revisions is the port for the storage of revisions.
type Revisions interface {
	// Recover removes the remains of writes that did not complete.
	Recover() error
	List() ([]vault.Revision, error)
	Read(number uint64) ([]byte, error)
	Write(rev vault.Revision, data []byte) error
	Delete(number uint64) error
}

// Devices is the port for the storage of the device list.
type Devices interface {
	Load() ([]vault.Device, error)
	Save(devices []vault.Device) error
}

// Events is the port that tells connected devices about a new revision.
type Events interface {
	Publish(rev vault.Revision)
}

// Retention is the retention configuration of the server.
type Retention struct {
	Enabled           bool
	Policy            retention.Policy
	ProtectMergeBases bool
}

// Config is the configuration of the service.
type Config struct {
	Retention Retention
	// AdminToken allows device management. Empty turns it off.
	AdminToken string
	// MaxStorage is the largest total size of all revisions, in bytes.
	// 0 is no limit.
	MaxStorage int64
	// Logger gets the errors that do not fail a request. Nil drops them.
	Logger *slog.Logger
	// Now and Random are for tests. Nil uses the clock and crypto/rand.
	Now    func() time.Time
	Random io.Reader
}

// Service runs the use cases of the server for one vault.
type Service struct {
	config    Config
	revisions Revisions
	devices   Devices
	events    Events
	// revLock serializes writes, so that two uploads cannot both win.
	// A call that needs both locks takes revLock first, then devLock.
	revLock sync.RWMutex
	revList []vault.Revision
	devLock sync.RWMutex
	devList []vault.Device
}

// New recovers the storage and loads the revisions and the devices.
func New(config Config, revisions Revisions, devices Devices, events Events) (*Service, error) {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Random == nil {
		config.Random = rand.Reader
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	if err := revisions.Recover(); err != nil {
		return nil, err
	}
	revList, err := revisions.List()
	if err != nil {
		return nil, err
	}
	devList, err := devices.Load()
	if err != nil {
		return nil, err
	}
	return &Service{
		config: config, revisions: revisions, devices: devices, events: events,
		revList: revList, devList: devList,
	}, nil
}

// Latest returns the latest revision, or vault.ErrNotFound if the vault
// is empty.
func (service *Service) Latest() (vault.Revision, error) {
	service.revLock.RLock()
	defer service.revLock.RUnlock()
	latest, ok := vault.Latest(service.revList)
	if !ok {
		return vault.Revision{}, vault.ErrNotFound
	}
	return latest, nil
}

// Revisions returns all stored revisions, the oldest first.
func (service *Service) Revisions() []vault.Revision {
	service.revLock.RLock()
	defer service.revLock.RUnlock()
	revs := slices.Clone(service.revList)
	slices.SortFunc(revs, func(left, right vault.Revision) int {
		return cmp.Compare(left.Number, right.Number)
	})
	return revs
}

// Revision returns the metadata of one revision.
func (service *Service) Revision(number uint64) (vault.Revision, error) {
	service.revLock.RLock()
	defer service.revLock.RUnlock()
	return vault.Find(service.revList, number)
}

// Download returns a revision and its data. It checks the data against
// the SHA-256 digest in the metadata.
func (service *Service) Download(number uint64) (vault.Revision, []byte, error) {
	service.revLock.RLock()
	defer service.revLock.RUnlock()
	return service.read(number)
}

func (service *Service) read(number uint64) (vault.Revision, []byte, error) {
	rev, err := vault.Find(service.revList, number)
	if err != nil {
		return rev, nil, err
	}
	data, err := service.revisions.Read(number)
	if err != nil {
		return rev, nil, err
	}
	if vault.Sum(data) != rev.SHA256 {
		return rev, nil, vault.ErrCorrupt
	}
	return rev, data, nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/403-html/keerelay/core/retention"
	"github.com/403-html/keerelay/core/vault"
)

var errBoom = errors.New("boom")

// memRevisions is a Revisions port in memory.
type memRevisions struct {
	meta       map[uint64]vault.Revision
	data       map[uint64][]byte
	failWrite  bool
	failDelete bool
	recoverErr error
	listErr    error
}

func newMemRevisions() *memRevisions {
	return &memRevisions{meta: map[uint64]vault.Revision{}, data: map[uint64][]byte{}}
}

func (store *memRevisions) Recover() error { return store.recoverErr }

func (store *memRevisions) List() ([]vault.Revision, error) {
	var revs []vault.Revision
	for _, rev := range store.meta {
		revs = append(revs, rev)
	}
	return revs, store.listErr
}

func (store *memRevisions) Read(number uint64) ([]byte, error) {
	data, ok := store.data[number]
	if !ok {
		return nil, vault.ErrNotFound
	}
	return data, nil
}

func (store *memRevisions) Write(rev vault.Revision, data []byte) error {
	if store.failWrite {
		return errBoom
	}
	store.meta[rev.Number], store.data[rev.Number] = rev, bytes.Clone(data)
	return nil
}

func (store *memRevisions) Delete(number uint64) error {
	if store.failDelete {
		return errBoom
	}
	delete(store.meta, number)
	delete(store.data, number)
	return nil
}

// memDevices is a Devices port in memory.
type memDevices struct {
	list     []vault.Device
	failSave bool
	loadErr  error
}

func (store *memDevices) Load() ([]vault.Device, error) { return store.list, store.loadErr }

func (store *memDevices) Save(devices []vault.Device) error {
	if store.failSave {
		return errBoom
	}
	store.list = devices
	return nil
}

// recorder is an Events port that keeps the published revisions.
type recorder struct{ revs []vault.Revision }

func (events *recorder) Publish(rev vault.Revision) { events.revs = append(events.revs, rev) }

// fixture is a service with stores in memory and a clock that the test
// can move.
type fixture struct {
	service   *Service
	revisions *memRevisions
	devices   *memDevices
	events    *recorder
	now       time.Time
	// writer is a registered device for uploads.
	writer string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fix := &fixture{
		revisions: newMemRevisions(), devices: &memDevices{}, events: &recorder{},
		now: time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC),
	}
	config := Config{
		Now:       func() time.Time { return fix.now },
		Retention: Retention{Enabled: true, Policy: retention.Policy{Location: time.UTC}, ProtectMergeBases: true},
	}
	service, err := New(config, fix.revisions, fix.devices, fix.events)
	if err != nil {
		t.Fatal(err)
	}
	fix.service = service
	device, _ := fix.register(t, "writer")
	fix.writer = device.DeviceID
	return fix
}

func (fix *fixture) register(t *testing.T, name string) (vault.Device, string) {
	t.Helper()
	device, token, err := fix.add(name)
	if err != nil {
		t.Fatal(err)
	}
	return device, token
}

// add registers a device with a code, as a new device does.
func (fix *fixture) add(name string) (vault.Device, string, error) {
	code, err := fix.service.NewCode()
	if err != nil {
		return vault.Device{}, "", err
	}
	return fix.service.Pair(code.Text, name, "test")
}

func upload(device string, data string, pre vault.Preconditions) vault.Upload {
	return vault.Upload{
		Device: device, Preconditions: pre,
		Digest: vault.FormatDigest(vault.Sum([]byte(data))), Data: []byte(data),
	}
}

func create() vault.Preconditions { return vault.Preconditions{IfNoneMatch: "*"} }

func after(number uint64) vault.Preconditions {
	return vault.Preconditions{IfMatch: vault.ETag(number)}
}

func (fix *fixture) mustUpload(t *testing.T, device string, data string, pre vault.Preconditions) vault.Revision {
	t.Helper()
	rev, err := fix.service.Upload(upload(device, data, pre))
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

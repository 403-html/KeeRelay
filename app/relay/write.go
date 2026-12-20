// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"log/slog"

	"github.com/403-html/keerelay/core/vault"
)

// Upload stores the data as a new revision. It rejects an upload that
// does not start from the latest revision, or whose digest is wrong.
func (service *Service) Upload(upload vault.Upload) (vault.Revision, error) {
	sum, err := vault.ParseDigest(upload.Digest)
	if err != nil {
		return vault.Revision{}, err
	}
	if vault.Sum(upload.Data) != sum {
		return vault.Revision{}, vault.ErrDigest
	}
	service.revLock.Lock()
	defer service.revLock.Unlock()
	rev, err := service.next(upload.Device, upload.Preconditions)
	if err != nil {
		return rev, err
	}
	rev.SHA256, rev.Size = sum, int64(len(upload.Data))
	if err := service.commit(rev, upload.Data); err != nil {
		return rev, err
	}
	service.saveBase(upload.Device, rev.Number)
	return rev, nil
}

// saveBase records the new merge base of the uploader. The revision is
// stored already, so an error here goes to the log and not to the device.
func (service *Service) saveBase(device string, number uint64) {
	if err := service.setBase(device, number); err != nil {
		service.config.Logger.Warn("the merge base was not saved",
			slog.String("device", device), slog.Uint64("revision", number),
			slog.String("error", err.Error()))
	}
}

// Restore stores the data of an old revision as a new revision.
// The old revision stays as it is.
func (service *Service) Restore(device string, number uint64, pre vault.Preconditions) (vault.Revision, error) {
	service.revLock.Lock()
	defer service.revLock.Unlock()
	old, data, err := service.read(number)
	if err != nil {
		return old, err
	}
	rev, err := service.next(device, pre)
	if err != nil {
		return rev, err
	}
	rev.SHA256, rev.Size, rev.RestoredFrom = old.SHA256, old.Size, old.Number
	return rev, service.commit(rev, data)
}

// next checks the preconditions and returns the metadata of the next
// revision, without a digest and a size.
func (service *Service) next(device string, pre vault.Preconditions) (vault.Revision, error) {
	latest, exists := vault.Latest(service.revList)
	if err := vault.CheckWrite(latest, exists, pre); err != nil {
		return vault.Revision{}, err
	}
	return vault.Revision{
		Number:  latest.Number + 1,
		Created: service.config.Now().UTC(),
		Device:  device,
		Parent:  latest.Number,
	}, nil
}

// commit stores a new revision. If the storage is full, it runs the
// cleanup first. The caller holds revLock.
func (service *Service) commit(rev vault.Revision, data []byte) error {
	if err := service.makeRoom(rev.Size); err != nil {
		return err
	}
	if err := service.revisions.Write(rev, data); err != nil {
		return err
	}
	service.revList = append(service.revList, rev)
	service.events.Publish(rev)
	return nil
}

func (service *Service) makeRoom(size int64) error {
	limit := service.config.MaxStorage
	if vault.CheckStorage(service.revList, size, limit) == nil {
		return nil
	}
	if _, err := service.cleanup(); err != nil {
		return err
	}
	return vault.CheckStorage(service.revList, size, limit)
}

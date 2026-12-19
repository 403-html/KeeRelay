// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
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
	service.lock.Lock()
	defer service.lock.Unlock()
	rev, err := service.next(upload.Device, upload.Preconditions)
	if err != nil {
		return rev, err
	}
	rev.SHA256, rev.Size = sum, int64(len(upload.Data))
	if err := service.commit(rev, upload.Data); err != nil {
		return rev, err
	}
	return rev, service.setBase(upload.Device, rev.Number)
}

// Restore stores the data of an old revision as a new revision.
// The old revision stays as it is.
func (service *Service) Restore(device string, number uint64, pre vault.Preconditions) (vault.Revision, error) {
	service.lock.Lock()
	defer service.lock.Unlock()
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

func (service *Service) commit(rev vault.Revision, data []byte) error {
	if err := service.revisions.Write(rev, data); err != nil {
		return err
	}
	service.revList = append(service.revList, rev)
	service.events.Publish(rev)
	return nil
}

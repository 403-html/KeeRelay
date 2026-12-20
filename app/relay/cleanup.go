// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package relay

import (
	"slices"

	"github.com/403-html/keerelay/core/retention"
	"github.com/403-html/keerelay/core/vault"
)

// Cleanup deletes the revisions that the retention policy does not keep.
// It returns the numbers of the deleted revisions.
func (service *Service) Cleanup() ([]uint64, error) {
	service.revLock.Lock()
	defer service.revLock.Unlock()
	return service.cleanup()
}

// cleanup deletes the expired revisions. The caller holds revLock.
func (service *Service) cleanup() ([]uint64, error) {
	if !service.config.Retention.Enabled {
		return nil, nil
	}
	expired := retention.Expired(service.snapshots(), service.config.Now(),
		service.config.Retention.Policy, service.protected())
	for i, number := range expired {
		if err := service.revisions.Delete(number); err != nil {
			return expired[:i], err
		}
		service.revList = slices.DeleteFunc(service.revList, func(rev vault.Revision) bool {
			return rev.Number == number
		})
	}
	return expired, nil
}

// protected returns the revisions that the cleanup must not delete,
// other than the revisions that the policy keeps.
func (service *Service) protected() map[uint64]bool {
	if !service.config.Retention.ProtectMergeBases {
		return nil
	}
	service.devLock.RLock()
	defer service.devLock.RUnlock()
	return vault.MergeBases(service.devList)
}

func (service *Service) snapshots() []retention.Snapshot {
	snaps := make([]retention.Snapshot, len(service.revList))
	for i, rev := range service.revList {
		snaps[i] = retention.Snapshot{Number: rev.Number, Created: rev.Created}
	}
	return snaps
}

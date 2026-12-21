// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import gkp "github.com/tobischo/gokeepasslib/v3"

// deletedVersion is the version of an object with a deletion record.
const deletedVersion = "deleted"

// itemKey identifies an entry or a group.
type itemKey struct {
	group bool
	id    uuid
}

// Stale reports if local comes from before and not from written. The sync
// replaced before with written. An app that did not reload the file then
// saves the version of before for an object that written changed.
func Stale(before, written, local *gkp.Database) (bool, error) {
	var maps [3]map[itemKey]string
	for i, db := range []*gkp.Database{before, written, local} {
		tree, err := newTree(db)
		if err != nil {
			return false, err
		}
		maps[i] = tree.versions()
	}
	old, replaced, saved := maps[0], maps[1], maps[2]
	for key := range union(old, replaced) {
		if old[key] != replaced[key] && saved[key] == old[key] {
			return true, nil
		}
	}
	return false, nil
}

// versions returns a text for each object that changes with each edit or
// move. A deleted object has deletedVersion.
func (tree *tree) versions() map[itemKey]string {
	list := map[itemKey]string{}
	for _, deleted := range tree.db.Content.Root.DeletedObjects {
		list[itemKey{id: deleted.UUID}] = deletedVersion
		list[itemKey{group: true, id: deleted.UUID}] = deletedVersion
	}
	for id, node := range tree.entries {
		list[itemKey{id: id}] = tree.versionKey(node.entry) + "/" + hexID(node.parent)
	}
	for id, node := range tree.groups {
		list[itemKey{group: true, id: id}] = timeKey(node.group.Times.LastModificationTime) +
			"/" + groupFP(node.group) + "/" + hexID(node.parent)
	}
	return list
}

func union(left, right map[itemKey]string) map[itemKey]bool {
	keys := map[itemKey]bool{}
	for _, list := range []map[itemKey]string{left, right} {
		for key := range list {
			keys[key] = true
		}
	}
	return keys
}

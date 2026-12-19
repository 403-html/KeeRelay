// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	gkp "github.com/tobischo/gokeepasslib/v3"
)

type uuid = gkp.UUID

func hexID(id uuid) string { return hex.EncodeToString(id[:]) }

// node is one entry or group in a tree, with its place in the tree.
type node struct {
	entry  *gkp.Entry
	group  *gkp.Group
	parent uuid
	order  int
}

// tree is an index of one database by UUID.
type tree struct {
	db       *gkp.Database
	root     uuid
	entries  map[uuid]node
	groups   map[uuid]node
	binaries map[int][32]byte
}

func newTree(db *gkp.Database) (*tree, error) {
	if db == nil || db.Content == nil || db.Content.Root == nil {
		return nil, fmt.Errorf("%w: no root", ErrStructure)
	}
	if len(db.Content.Root.Groups) != 1 {
		return nil, fmt.Errorf("%w: need one root group", ErrStructure)
	}
	tree := &tree{
		db:       db,
		entries:  map[uuid]node{},
		groups:   map[uuid]node{},
		binaries: map[int][32]byte{},
	}
	if err := tree.indexBinaries(); err != nil {
		return nil, err
	}
	root := &db.Content.Root.Groups[0]
	tree.root = root.UUID
	tree.groups[root.UUID] = node{group: root}
	if err := tree.walk(root); err != nil {
		return nil, err
	}
	return tree, tree.checkRefs()
}

func (tree *tree) indexBinaries() error {
	pool := tree.db.Content.Meta.Binaries
	if tree.db.Header.IsKdbx4() {
		pool = tree.db.Content.InnerHeader.Binaries
	}
	for _, binary := range pool {
		data, err := binary.GetContentBytes()
		if err != nil {
			return fmt.Errorf("%w: binary %d: %v", ErrStructure, binary.ID, err)
		}
		tree.binaries[binary.ID] = sha256.Sum256(data)
	}
	return nil
}

func (tree *tree) walk(group *gkp.Group) error {
	for i := range group.Entries {
		entry := &group.Entries[i]
		if _, dup := tree.entries[entry.UUID]; dup {
			return fmt.Errorf("%w: duplicate entry %s", ErrStructure, hexID(entry.UUID))
		}
		tree.entries[entry.UUID] = node{entry: entry, parent: group.UUID, order: i}
	}
	for i := range group.Groups {
		child := &group.Groups[i]
		if _, dup := tree.groups[child.UUID]; dup {
			return fmt.Errorf("%w: duplicate group %s", ErrStructure, hexID(child.UUID))
		}
		tree.groups[child.UUID] = node{group: child, parent: group.UUID, order: i}
		if err := tree.walk(child); err != nil {
			return err
		}
	}
	return nil
}

// binaryHash returns the content hash of a binary reference.
func (tree *tree) binaryHash(id int) ([32]byte, error) {
	hash, ok := tree.binaries[id]
	if !ok {
		return hash, fmt.Errorf("%w: missing binary %d", ErrStructure, id)
	}
	return hash, nil
}

func (tree *tree) findBinary(id int) *gkp.Binary { return tree.db.FindBinary(id) }

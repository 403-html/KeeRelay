// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

// builder makes the merged database from the decisions.
type builder struct {
	merger   *merger
	out      *gkp.Database
	pool     map[[32]byte]int
	entryKid map[uuid][]uuid
	groupKid map[uuid][]uuid
	// written counts the entries in the output tree.
	written int
}

// clone returns a deep copy of v. Unexported fields are not copied.
// JSON keeps pointers to zero values, gob does not.
func clone[Value any](value Value) Value {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var out Value
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

func (merger *merger) keptEntries() int {
	count := 0
	for _, decision := range merger.entries {
		if decision.keep {
			count++
		}
	}
	return count
}

func ptr[Value any](value Value) *Value { return &value }

func (merger *merger) build() (*gkp.Database, error) {
	local := merger.trees[iLocal].db
	out := &gkp.Database{
		Options:     local.Options,
		Credentials: local.Credentials,
		Header:      ptr(clone(*local.Header)),
		Content: &gkp.DBContent{
			XMLName: local.Content.XMLName,
			Unknown: local.Content.Unknown,
		},
	}
	if out.Header.IsKdbx4() {
		innerHeader := local.Content.InnerHeader
		out.Hashes = gkp.NewHashes(out.Header)
		out.Content.InnerHeader = &gkp.InnerHeader{
			InnerRandomStreamID:  innerHeader.InnerRandomStreamID,
			InnerRandomStreamKey: bytes.Clone(innerHeader.InnerRandomStreamKey),
		}
	}
	out.Content.Meta = merger.meta
	builder := &builder{merger: merger, out: out, pool: map[[32]byte]int{}}
	builder.sortChildren()
	root, err := builder.group(merger.trees[iLocal].root)
	if err != nil {
		return nil, err
	}
	if builder.written != merger.keptEntries() {
		return nil, fmt.Errorf("%w: kept entries are not in the tree", ErrStructure)
	}
	out.Content.Root = &gkp.RootData{
		Groups:         []gkp.Group{root},
		DeletedObjects: merger.deletedObjects(),
		Unknown:        local.Content.Root.Unknown,
	}
	return out, nil
}

// sortChildren puts the kept children of each group in a stable order.
// Local order comes first, then remote order, then UUID order.
func (builder *builder) sortChildren() {
	builder.entryKid = builder.kids(builder.merger.allIDs(false), builder.merger.entries, false)
	builder.groupKid = builder.kids(builder.merger.allIDs(true), builder.merger.groups, true)
}

func (builder *builder) kids(ids []uuid, decisions map[uuid]decision, groups bool) map[uuid][]uuid {
	out := map[uuid][]uuid{}
	rank := map[uuid][2]int{}
	for _, id := range ids {
		decision := decisions[id]
		if !decision.keep || (groups && id == builder.merger.trees[iLocal].root) {
			continue
		}
		out[decision.parent] = append(out[decision.parent], id)
		rank[id] = builder.rank(id, decision.parent, groups)
	}
	for _, list := range out {
		slices.SortStableFunc(list, func(leftID, rightID uuid) int {
			left, right := rank[leftID], rank[rightID]
			return cmp.Or(cmp.Compare(left[0], right[0]), cmp.Compare(left[1], right[1]))
		})
	}
	return out
}

// rankNew sorts a child after the children that local or remote has.
const rankNew = 2

func (builder *builder) rank(id, parent uuid, groups bool) [2]int {
	for rank, i := range []int{iLocal, iRemote} {
		src := builder.merger.trees[i].entries
		if groups {
			src = builder.merger.trees[i].groups
		}
		if node, ok := src[id]; ok && node.parent == parent {
			return [2]int{rank, node.order}
		}
	}
	return [2]int{rankNew, 0}
}

func (builder *builder) group(id uuid) (gkp.Group, error) {
	decision := builder.merger.groups[id]
	group := clone(*builder.merger.trees[decision.content].groups[id].group)
	group.Entries, group.Groups = nil, nil
	if moved := builder.mover(id, decision, true); moved != nil {
		group.Times.LocationChanged = clone(moved.group.Times.LocationChanged)
	}
	for _, eid := range builder.entryKid[id] {
		entry, err := builder.entry(eid)
		if err != nil {
			return group, err
		}
		group.Entries = append(group.Entries, entry)
		builder.written++
	}
	for _, gid := range builder.groupKid[id] {
		child, err := builder.group(gid)
		if err != nil {
			return group, err
		}
		group.Groups = append(group.Groups, child)
	}
	return group, nil
}

func (builder *builder) entry(id uuid) (gkp.Entry, error) {
	decision := builder.merger.entries[id]
	src := builder.merger.trees[decision.content]
	entry := clone(*src.entries[id].entry)
	entry.Histories = nil
	if err := builder.remap(&entry, src); err != nil {
		return entry, err
	}
	if moved := builder.mover(id, decision, false); moved != nil {
		entry.Times.LocationChanged = clone(moved.entry.Times.LocationChanged)
	}
	current := src.versionKey(src.entries[id].entry)
	if decision.patched {
		if err := builder.patchFromRemote(&entry, id, decision.fromRemote); err != nil {
			return entry, err
		}
		current = builder.patchedKey(id, decision)
		builder.patchTime(&entry, id, current)
	}
	hist, err := builder.history(id, decision, current)
	if err != nil {
		return entry, err
	}
	if len(hist) > 0 {
		entry.Histories = []gkp.History{{Entries: hist}}
	}
	return entry, nil
}

// mover returns the node of the side whose location the merge used, if
// it is not the side of the content. Otherwise it returns nil.
func (builder *builder) mover(id uuid, decision decision, groups bool) *node {
	nodes := func(i int) map[uuid]node {
		if groups {
			return builder.merger.trees[i].groups
		}
		return builder.merger.trees[i].entries
	}
	if nodes(decision.content)[id].parent == decision.parent {
		return nil
	}
	for _, i := range []int{iLocal, iRemote} {
		found, ok := nodes(i)[id]
		if ok && found.parent == decision.parent {
			return &found
		}
	}
	return nil
}

// patchTime sets the time of a patched entry. An entry equal to remote
// gets the time of remote. A new version gets the merge time.
func (builder *builder) patchTime(entry *gkp.Entry, id uuid, current string) {
	if current != "" {
		remote := builder.merger.trees[iRemote].entries[id].entry
		entry.Times.LastModificationTime = clone(remote.Times.LastModificationTime)
		return
	}
	entry.Times.LastModificationTime = &wrappers.TimeWrapper{Time: builder.merger.now()}
}

// patchedKey returns the version key of the remote entry if the patched
// entry has the same fields. Then the remote version is not history.
func (builder *builder) patchedKey(id uuid, decision decision) string {
	if !coversDiff(builder.merger.items[id].fields, decision.fromRemote) {
		return ""
	}
	remote := builder.merger.trees[iRemote]
	return remote.versionKey(remote.entries[id].entry)
}

// patchFromRemote copies the fields in keys from the remote entry to e.
func (builder *builder) patchFromRemote(entry *gkp.Entry, id uuid, keys []string) error {
	src := builder.merger.trees[iRemote]
	remote := clone(*src.entries[id].entry)
	remote.Histories = nil
	if err := builder.remap(&remote, src); err != nil {
		return err
	}
	patch(entry, &remote, keys)
	return nil
}

// version is one past version of an entry and the tree it is from.
type version struct {
	key   string
	entry *gkp.Entry
	src   *tree
}

// history merges the histories of all sides. Versions that a conflict
// replaced and the base version also go into the history.
func (builder *builder) history(id uuid, decision decision, current string) ([]gkp.Entry, error) {
	versions := &versions{seen: map[string]bool{current: true}}
	for _, i := range []int{decision.content, other(decision.content), iBase} {
		if node, ok := builder.merger.trees[i].entries[id]; ok {
			versions.addHistory(builder.merger.trees[i], node.entry)
		}
	}
	for _, i := range append(decision.toHistory, iBase) {
		if node, ok := builder.merger.trees[i].entries[id]; ok {
			versions.add(builder.merger.trees[i], node.entry)
		}
	}
	slices.SortStableFunc(versions.list, func(left, right version) int {
		return strings.Compare(left.key, right.key)
	})
	out := make([]gkp.Entry, 0, len(versions.list))
	for _, version := range versions.list {
		entry := clone(*version.entry)
		entry.Histories = nil
		if err := builder.remap(&entry, version.src); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

// versions is a list of entry versions without duplicates.
type versions struct {
	seen map[string]bool
	list []version
}

func (versions *versions) add(tree *tree, entry *gkp.Entry) {
	key := tree.versionKey(entry)
	if !versions.seen[key] {
		versions.seen[key] = true
		versions.list = append(versions.list, version{key, entry, tree})
	}
}

func (versions *versions) addHistory(tree *tree, entry *gkp.Entry) {
	for _, old := range entry.Histories {
		for j := range old.Entries {
			versions.add(tree, &old.Entries[j])
		}
	}
}

// remap moves the binaries of e from src into the output pool.
func (builder *builder) remap(entry *gkp.Entry, src *tree) error {
	for i := range entry.Binaries {
		id, err := builder.addBinary(src, entry.Binaries[i].Value.ID)
		if err != nil {
			return err
		}
		entry.Binaries[i].Value.ID = id
	}
	return nil
}

func (builder *builder) addBinary(src *tree, id int) (int, error) {
	hash, err := src.binaryHash(id)
	if err != nil {
		return 0, err
	}
	if nid, ok := builder.pool[hash]; ok {
		return nid, nil
	}
	bin := src.findBinary(id)
	pool := &builder.out.Content.Meta.Binaries
	if builder.out.Header.IsKdbx4() {
		pool = &builder.out.Content.InnerHeader.Binaries
	}
	nid := len(*pool)
	if src.db.Header.IsKdbx4() == builder.out.Header.IsKdbx4() {
		copied := *bin
		copied.ID = nid
		*pool = append(*pool, copied)
	} else {
		data, err := bin.GetContentBytes()
		if err != nil {
			return 0, err
		}
		nid = builder.out.AddBinary(data).ID
	}
	builder.pool[hash] = nid
	return nid, nil
}

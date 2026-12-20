// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package merge does a three-way merge of KeePass databases.
// It works on decoded databases. It never changes its inputs.
package merge

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
)

// Result is the output of Merge.
type Result struct {
	// Database is the merged database. Its header and key come from local.
	Database *gkp.Database
	// Plan lists the changes and conflicts. It is deterministic.
	Plan Plan
}

// merger holds the state of one merge.
type merger struct {
	trees    [3]*tree
	opts     Options
	entries  map[uuid]decision
	groups   map[uuid]decision
	items    map[uuid]item
	gitems   map[uuid]item
	choices  map[uuid]Choice
	used     map[uuid]bool
	warnings []Conflict
	meta     *gkp.MetaData
	metaOps  []Change
}

// Merge merges local and remote, with base as the common ancestor.
// Unresolved conflicts never lose data. See Plan.Conflicts.
func Merge(base, local, remote *gkp.Database, opts Options) (*Result, error) {
	merger := &merger{opts: opts}
	for i, db := range []*gkp.Database{base, local, remote} {
		tree, err := newTree(db)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sideOf[i], err)
		}
		merger.trees[i] = tree
	}
	if merger.trees[iBase].root != merger.trees[iLocal].root || merger.trees[iBase].root != merger.trees[iRemote].root {
		return nil, ErrUnrelated
	}
	if err := merger.parseChoices(); err != nil {
		return nil, err
	}
	merger.plan()
	if err := merger.checkChoicesUsed(); err != nil {
		return nil, err
	}
	db, err := merger.build()
	if err != nil {
		return nil, err
	}
	return &Result{Database: db, Plan: merger.result()}, nil
}

func (merger *merger) parseChoices() error {
	merger.choices = map[uuid]Choice{}
	merger.used = map[uuid]bool{}
	for key, choice := range merger.opts.Resolutions {
		if key == MetaKey {
			if choice != ChoiceLocal && choice != ChoiceRemote {
				return fmt.Errorf("%w: bad choice %q for meta", ErrResolve, choice)
			}
			continue
		}
		raw, err := hex.DecodeString(key)
		if err != nil || len(raw) != len(uuid{}) {
			return fmt.Errorf("%w: bad uuid %q", ErrResolve, key)
		}
		if choice != ChoiceLocal && choice != ChoiceRemote {
			return fmt.Errorf("%w: bad choice %q for %s", ErrResolve, choice, key)
		}
		var id uuid
		copy(id[:], raw)
		merger.choices[id] = choice
	}
	return nil
}

// checkChoicesUsed refuses a choice without a conflict. A choice for one
// group can end the conflict of another group, for example in a loop of
// moves. So a conflict of the plan without choices is also valid.
func (merger *merger) checkChoicesUsed() error {
	possible := conflictsOf(merger.trees)
	for id := range merger.choices {
		if !merger.used[id] && !possible[id] {
			return fmt.Errorf("%w: no conflict for %s", ErrResolve, hexID(id))
		}
	}
	if _, ok := merger.opts.Resolutions[MetaKey]; ok && !merger.used[uuid{}] {
		return fmt.Errorf("%w: no conflict for meta", ErrResolve)
	}
	return nil
}

// conflictsOf returns the objects with a conflict if there are no choices.
func conflictsOf(trees [3]*tree) map[uuid]bool {
	first := &merger{trees: trees}
	first.plan()
	found := map[uuid]bool{}
	for _, decisions := range []map[uuid]decision{first.entries, first.groups} {
		for id, decision := range decisions {
			if decision.conflict != nil {
				found[id] = true
			}
		}
	}
	return found
}

func (merger *merger) now() time.Time {
	if merger.opts.Now != nil {
		return merger.opts.Now()
	}
	return time.Now()
}

func (merger *merger) plan() {
	merger.items, merger.gitems = map[uuid]item{}, map[uuid]item{}
	merger.entries, merger.groups = map[uuid]decision{}, map[uuid]decision{}
	for _, id := range merger.allIDs(false) {
		merger.items[id] = merger.entryItem(id)
		merger.entries[id] = merger.decideOne(merger.items[id])
	}
	for _, id := range merger.allIDs(true) {
		merger.gitems[id] = merger.groupItem(id)
		merger.groups[id] = merger.decideOne(merger.gitems[id])
	}
	root := merger.groups[merger.trees[iLocal].root]
	root.keep, root.parent = true, uuid{}
	merger.groups[merger.trees[iLocal].root] = root
	merger.keepParents()
	merger.breakCycles()
	merger.meta = merger.mergeMeta()
}

func (merger *merger) decideOne(item item) decision {
	choice := merger.choices[item.id]
	decision := decide(item, choice)
	if decision.conflict != nil && choice != "" {
		merger.used[item.id] = true
	}
	return decision
}

// allIDs returns the sorted union of entry or group UUIDs.
func (merger *merger) allIDs(groups bool) []uuid {
	seen := map[uuid]bool{}
	for _, tree := range merger.trees {
		src := tree.entries
		if groups {
			src = tree.groups
		}
		for id := range src {
			seen[id] = true
		}
	}
	ids := make([]uuid, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sortIDs(ids)
	return ids
}

// sortIDs sorts ids by their bytes, which is also the order of hexID.
func sortIDs(ids []uuid) {
	slices.SortFunc(ids, func(left, right uuid) int { return bytes.Compare(left[:], right[:]) })
}

func (merger *merger) entryItem(id uuid) item {
	item := item{obj: ObjEntry, id: id}
	for i, tree := range merger.trees {
		node, ok := tree.entries[id]
		if ok {
			item.has[i], item.parent[i], item.fingerprints[i] = true, node.parent, tree.entryFP(node.entry)
			item.fields[i] = tree.fields(node.entry)
		}
	}
	return item
}

func (merger *merger) groupItem(id uuid) item {
	item := item{obj: ObjGroup, id: id}
	for i, tree := range merger.trees {
		node, ok := tree.groups[id]
		if ok {
			item.has[i], item.parent[i], item.fingerprints[i] = true, node.parent, groupFP(node.group)
		}
	}
	return item
}

// keepParents keeps each deleted group that still has a kept child.
func (merger *merger) keepParents() {
	for _, id := range merger.allIDs(false) {
		if decision := merger.entries[id]; decision.keep {
			merger.keepGroup(decision.parent)
		}
	}
	for _, id := range merger.allIDs(true) {
		if decision := merger.groups[id]; decision.keep && id != merger.trees[iLocal].root {
			merger.keepGroup(decision.parent)
		}
	}
}

// keepGroup keeps a group and its deleted parents. The root ends the
// walk, so the walk always ends.
func (merger *merger) keepGroup(id uuid) {
	for root := merger.trees[iLocal].root; id != root; {
		decision, ok := merger.groups[id]
		if !ok || decision.keep {
			return
		}
		item := merger.gitems[id]
		decision.keep, decision.content = true, firstSide(item)
		decision.changes = nil
		decision.conflict = item.conflict(DeleteNonEmpty, merger.useChoice(id),
			"kept group, it has kept children")
		merger.groups[id] = decision
		id = decision.parent
	}
}

// useChoice returns the choice for id and marks it as used. A choice
// cannot change the outcome of a conflict that the merge must keep.
func (merger *merger) useChoice(id uuid) Choice {
	choice := merger.choices[id]
	if choice != "" {
		merger.used[id] = true
	}
	return choice
}

func firstSide(item item) int {
	for _, i := range []int{iLocal, iRemote, iBase} {
		if item.has[i] {
			return i
		}
	}
	return iBase
}

// breakCycles undoes group moves that make a cycle.
func (merger *merger) breakCycles() {
	for _, id := range merger.allIDs(true) {
		if !merger.groups[id].keep {
			continue
		}
		for merger.inCycle(id) {
			decision := merger.groups[id]
			item := merger.gitems[id]
			decision.parent = item.parent[iBase]
			if !item.has[iBase] || decision.parent == merger.groups[id].parent {
				decision.parent = merger.trees[iLocal].root
			}
			decision.conflict = item.conflict(MoveMove, merger.useChoice(id),
				"move undone, it made a cycle")
			merger.groups[id] = decision
			// The new parent can be a deleted group. Keep it.
			merger.keepGroup(decision.parent)
		}
	}
}

// inCycle reports whether the parents of a kept group lead back to it.
// keepParents makes sure that all these parents are kept.
func (merger *merger) inCycle(id uuid) bool {
	root := merger.trees[iLocal].root
	seen := map[uuid]bool{}
	for cur := id; cur != root; cur = merger.groups[cur].parent {
		if seen[cur] {
			return true
		}
		if _, ok := merger.groups[cur]; !ok {
			return false
		}
		seen[cur] = true
	}
	return false
}

func (merger *merger) result() Plan {
	plan := Plan{Changes: []Change{}, Conflicts: []Conflict{}}
	collect := func(ids []uuid, decisions map[uuid]decision) {
		for _, id := range ids {
			decision := decisions[id]
			plan.Changes = append(plan.Changes, decision.changes...)
			if decision.conflict != nil {
				plan.Conflicts = append(plan.Conflicts, *decision.conflict)
			}
		}
	}
	plan.Changes = append(plan.Changes, merger.metaOps...)
	collect(merger.allIDs(true), merger.groups)
	collect(merger.allIDs(false), merger.entries)
	plan.Conflicts = append(plan.Conflicts, merger.warnings...)
	return plan
}

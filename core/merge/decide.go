// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import "fmt"

// Indexes of the sides in an item.
const (
	iBase = iota
	iLocal
	iRemote
)

var sideOf = [3]Side{Base, Local, Remote}

// item is one object as the three sides see it.
type item struct {
	obj          Object
	id           uuid
	has          [3]bool
	fingerprints [3]string
	parent       [3]uuid
	fields       [3]map[string]string
}

// decision is what the merge does with one object.
type decision struct {
	keep      bool
	content   int
	parent    uuid
	changes   []Change
	conflict  *Conflict
	toHistory []int
	// patched is true if the entry merges fields from both sides.
	patched    bool
	fromRemote []string
}

func (item item) changed(i int) bool { return item.fingerprints[i] != item.fingerprints[iBase] }

func (item item) change(operation Operation, src Side, parent uuid) Change {
	change := Change{Object: item.obj, UUID: hexID(item.id), Operation: operation, Source: src}
	if operation != OpDelete {
		change.Group = hexID(parent)
	}
	return change
}

func (item item) conflict(kind ConflictKind, choice Choice, outcome string) *Conflict {
	res := string(choice)
	if choice == "" {
		res = Unresolved
	}
	return &Conflict{
		Object: item.obj, UUID: hexID(item.id), Kind: kind,
		Resolution: res, Outcome: outcome,
	}
}

func other(i int) int { return iLocal + iRemote - i }

func choiceIndex(choice Choice) int {
	if choice == ChoiceRemote {
		return iRemote
	}
	return iLocal
}

// decide returns the decision for one object. choice may be empty.
func decide(item item, choice Choice) decision {
	switch {
	case !item.has[iBase]:
		return decideAdded(item, choice)
	case !item.has[iLocal] && !item.has[iRemote]:
		change := item.change(OpDelete, Both, uuid{})
		return decision{parent: item.parent[iBase], changes: []Change{change}}
	case !item.has[iLocal]:
		return decideDeleted(item, iLocal, choice)
	case !item.has[iRemote]:
		return decideDeleted(item, iRemote, choice)
	}
	return decidePresent(item, choice)
}

func decideAdded(item item, choice Choice) decision {
	if !item.has[iLocal] || !item.has[iRemote] {
		i := iLocal
		if !item.has[iLocal] {
			i = iRemote
		}
		change := item.change(OpAdd, sideOf[i], item.parent[i])
		return decision{keep: true, content: i, parent: item.parent[i],
			changes: []Change{change}}
	}
	if item.fingerprints[iLocal] == item.fingerprints[iRemote] {
		change := item.change(OpAdd, Both, item.parent[iLocal])
		return decision{keep: true, content: iLocal, parent: item.parent[iLocal],
			changes: []Change{change}}
	}
	win := choiceIndex(choice)
	decision := decision{keep: true, content: win, parent: item.parent[win],
		toHistory: []int{other(win)}}
	decision.changes = []Change{item.change(OpAdd, sideOf[win], decision.parent)}
	decision.conflict = item.conflict(AddAdd, choice,
		"kept "+string(sideOf[win])+", other version in history")
	return decision
}

// decideDeleted handles an object that side del deleted.
func decideDeleted(item item, del int, choice Choice) decision {
	kept := other(del)
	if !item.changed(kept) {
		change := item.change(OpDelete, sideOf[del], uuid{})
		return decision{parent: item.parent[kept], changes: []Change{change}}
	}
	if choice != "" && choiceIndex(choice) == del {
		decision := decision{parent: item.parent[kept]}
		decision.changes = []Change{item.change(OpDelete, sideOf[del], uuid{})}
		decision.conflict = item.conflict(DeleteModify, choice, "deleted")
		return decision
	}
	decision := decision{keep: true, content: kept, parent: item.parent[kept]}
	decision.changes = []Change{item.change(OpModify, sideOf[kept], decision.parent)}
	if decision.parent != item.parent[iBase] {
		decision.changes = append(decision.changes, item.change(OpMove, sideOf[kept], decision.parent))
	}
	decision.conflict = item.conflict(DeleteModify, choice,
		"kept modified "+string(sideOf[kept]))
	return decision
}

func decidePresent(item item, choice Choice) decision {
	decision := decision{keep: true}
	src, conflict := mergeContent(item, choice, &decision)
	if src != "" {
		decision.changes = append(decision.changes, item.change(OpModify, src, uuid{}))
	}
	parent, psrc, moveConflict := mergeParent(item, choice)
	decision.parent = parent
	if psrc != "" {
		decision.changes = append(decision.changes, item.change(OpMove, psrc, parent))
	}
	for i := range decision.changes {
		decision.changes[i].Group = hexID(parent)
	}
	switch {
	case conflict != nil:
		decision.conflict = conflict
	case moveConflict:
		decision.conflict = item.conflict(MoveMove, choice,
			"kept location of "+string(sideOf[choiceIndex(choice)]))
	}
	return decision
}

// mergeContent sets d.content. It returns the source side of a
// modification, or an empty side if the content did not change.
func mergeContent(item item, choice Choice, decision *decision) (Side, *Conflict) {
	localChanged, remoteChanged := item.changed(iLocal), item.changed(iRemote)
	switch {
	case !localChanged && !remoteChanged:
		decision.content = iLocal
		return "", nil
	case localChanged && !remoteChanged:
		decision.content = iLocal
		return Local, nil
	case !localChanged && remoteChanged:
		decision.content = iRemote
		return Remote, nil
	case item.fingerprints[iLocal] == item.fingerprints[iRemote]:
		decision.content = iLocal
		return Both, nil
	}
	if item.obj == ObjEntry {
		return mergeEntryFields(item, choice, decision)
	}
	win := choiceIndex(choice)
	decision.content = win
	return sideOf[win], item.conflict(ModifyModify, choice, "kept "+string(sideOf[win]))
}

// mergeEntryFields merges an entry that both sides changed, field by
// field. Only fields that both sides changed differently conflict.
func mergeEntryFields(item item, choice Choice, decision *decision) (Side, *Conflict) {
	win := choiceIndex(choice)
	fieldResult := mergeFields(item.fields, win)
	decision.content, decision.patched, decision.fromRemote = iLocal, len(fieldResult.fromRemote) > 0, fieldResult.fromRemote
	decision.toHistory = []int{iRemote}
	if decision.patched {
		decision.toHistory = []int{iLocal, iRemote}
	}
	if fieldResult.conflicts == 0 {
		return Both, nil
	}
	outcome := fmt.Sprintf("merged other fields, kept %s for %d fields, "+
		"both versions in history", sideOf[win], fieldResult.conflicts)
	return Both, item.conflict(ModifyModify, choice, outcome)
}

// mergeParent returns the new parent, the side that moved the object
// and true if both sides moved it to different groups.
func mergeParent(item item, choice Choice) (uuid, Side, bool) {
	base, local, remote := item.parent[iBase], item.parent[iLocal], item.parent[iRemote]
	switch {
	case local == remote && local == base:
		return base, "", false
	case local == remote:
		return local, Both, false
	case local == base:
		return remote, Remote, false
	case remote == base:
		return local, Local, false
	}
	win := choiceIndex(choice)
	return item.parent[win], sideOf[win], true
}

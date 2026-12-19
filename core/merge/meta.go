// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"sort"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

// MetaKey is the Resolutions key for the database settings.
const MetaKey = "meta"

// metaFP hashes the settings that a user changes.
// UI state, icons, custom data and binaries are not in it.
func metaFP(meta *gkp.MetaData) string {
	settings := clone(*meta)
	settings.Binaries, settings.CustomIcons, settings.CustomData = nil, nil, nil
	settings.HeaderHash, settings.Generator, settings.SettingsChanged = "", "", nil
	settings.LastSelectedGroup, settings.LastTopVisibleGroup = "", ""
	return hashJSON(settings)
}

// mergeMeta merges the database settings as one object.
// Custom icons and custom data merge by key.
func (merger *merger) mergeMeta() *gkp.MetaData {
	var metas [3]*gkp.MetaData
	var fps [3]string
	for i, tree := range merger.trees {
		metas[i] = tree.db.Content.Meta
		fps[i] = metaFP(metas[i])
	}
	item := item{obj: ObjMeta, fingerprints: fps}
	win := merger.metaWinner(item)
	out := clone(*metas[win])
	out.Binaries = nil
	out.HeaderHash = ""
	out.CustomIcons = mergeIcons(metas)
	out.CustomData = mergeCustomData(metas)
	return &out
}

func (merger *merger) metaWinner(item item) int {
	localChanged, remoteChanged := item.changed(iLocal), item.changed(iRemote)
	switch {
	case !localChanged && !remoteChanged:
		return iLocal
	case item.fingerprints[iLocal] == item.fingerprints[iRemote]:
		merger.metaOps = []Change{{Object: ObjMeta, Operation: OpModify, Source: Both}}
		return iLocal
	case !remoteChanged:
		merger.metaOps = []Change{{Object: ObjMeta, Operation: OpModify, Source: Local}}
		return iLocal
	case !localChanged:
		merger.metaOps = []Change{{Object: ObjMeta, Operation: OpModify, Source: Remote}}
		return iRemote
	}
	choice := merger.opts.Resolutions[MetaKey]
	if choice != "" {
		merger.used[uuid{}] = true
	}
	win := choiceIndex(choice)
	merger.metaOps = []Change{{Object: ObjMeta, Operation: OpModify, Source: sideOf[win]}}
	conflict := item.conflict(ModifyModify, choice, "kept "+string(sideOf[win]))
	conflict.UUID = ""
	merger.warnings = append(merger.warnings, *conflict)
	return win
}

func mergeIcons(metas [3]*gkp.MetaData) []gkp.CustomIcon {
	seen := map[uuid]bool{}
	var out []gkp.CustomIcon
	for _, i := range []int{iLocal, iRemote, iBase} {
		for _, icon := range metas[i].CustomIcons {
			if !seen[icon.UUID] {
				seen[icon.UUID] = true
				out = append(out, clone(icon))
			}
		}
	}
	return out
}

// mergeCustomData does a three-way merge of each custom data key.
// If both sides changed a key, local wins.
func mergeCustomData(metas [3]*gkp.MetaData) []gkp.CustomData {
	var vals [3]map[string]gkp.CustomData
	var keys []string
	seen := map[string]bool{}
	for _, i := range []int{iLocal, iRemote, iBase} {
		vals[i] = map[string]gkp.CustomData{}
		for _, custom := range metas[i].CustomData {
			vals[i][custom.Key] = custom
			if !seen[custom.Key] {
				seen[custom.Key] = true
				keys = append(keys, custom.Key)
			}
		}
	}
	var out []gkp.CustomData
	for _, key := range keys {
		if custom, ok := pickCustom(vals, key); ok {
			out = append(out, clone(custom))
		}
	}
	return out
}

func pickCustom(vals [3]map[string]gkp.CustomData, key string) (gkp.CustomData, bool) {
	base, inBase := vals[iBase][key]
	local, inLocal := vals[iLocal][key]
	remote, inRemote := vals[iRemote][key]
	if inLocal == inBase && local.Value == base.Value {
		return remote, inRemote
	}
	return local, inLocal
}

// deletedObjects merges the tombstones of all sides. It drops the
// tombstones of kept objects and adds tombstones for new deletions.
func (merger *merger) deletedObjects() []gkp.DeletedObjectData {
	seen := map[uuid]bool{}
	var out []gkp.DeletedObjectData
	for _, i := range []int{iLocal, iRemote, iBase} {
		for _, deleted := range merger.trees[i].db.Content.Root.DeletedObjects {
			if !seen[deleted.UUID] && !merger.kept(deleted.UUID) {
				seen[deleted.UUID] = true
				out = append(out, clone(deleted))
			}
		}
	}
	now := merger.now()
	for _, id := range merger.newDeletions(seen) {
		out = append(out, gkp.DeletedObjectData{
			UUID:         id,
			DeletionTime: &wrappers.TimeWrapper{Time: now},
		})
	}
	return out
}

func (merger *merger) kept(id uuid) bool { return merger.entries[id].keep || merger.groups[id].keep }

// newDeletions returns the sorted deleted objects that have no tombstone.
func (merger *merger) newDeletions(seen map[uuid]bool) []uuid {
	var added []uuid
	for _, decisions := range []map[uuid]decision{merger.entries, merger.groups} {
		for id, decision := range decisions {
			if !decision.keep && !seen[id] {
				added = append(added, id)
			}
		}
	}
	sort.Slice(added, func(i, j int) bool { return hexID(added[i]) < hexID(added[j]) })
	return added
}

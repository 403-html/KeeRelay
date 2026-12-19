// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"encoding/hex"
	"slices"
	"sort"
	"strconv"
	"strings"

	gkp "github.com/tobischo/gokeepasslib/v3"
)

// Field key prefixes. A key without a prefix is an entry property.
const (
	fieldString = "s:"
	fieldBinary = "b:"
	fieldCustom = "c:"
)

// decimal is the number base for numbers in field values.
const decimal = 10

// fields splits the content of e into fields. A missing key means that
// the field does not exist. Values are opaque and only compared.
func (tree *tree) fields(entry *gkp.Entry) map[string]string {
	result := map[string]string{
		"icon":        strconv.FormatInt(entry.IconID, decimal),
		"custom_icon": hexID(entry.CustomIconUUID),
		"fg":          entry.ForegroundColor,
		"bg":          entry.BackgroundColor,
		"url":         entry.OverrideURL,
		"tags":        entry.Tags,
		"expiry":      strconv.FormatBool(entry.Times.Expires.Bool) + timeKey(entry.Times.ExpiryTime),
		"auto_type":   hashJSON(entry.AutoType),
		"unknown":     hashJSON(entry.Unknown),
		"quality":     "",
	}
	if entry.QualityCheck != nil {
		result["quality"] = strconv.FormatBool(entry.QualityCheck.Bool)
	}
	for _, value := range entry.Values {
		result[fieldString+value.Key] = strconv.FormatBool(value.Value.Protected.Bool) + ":" + value.Value.Content
	}
	for _, binary := range entry.Binaries {
		hash := tree.binaries[binary.Value.ID]
		result[fieldBinary+binary.Name] = hex.EncodeToString(hash[:])
	}
	for _, custom := range entry.CustomData {
		result[fieldCustom+custom.Key] = custom.Value
	}
	return result
}

// fieldMerge is the result of a three-way merge of entry fields.
type fieldMerge struct {
	// fromRemote lists the fields that the result takes from remote.
	fromRemote []string
	// conflicts is the number of fields that both sides changed differently.
	conflicts int
}

// mergeFields merges the fields of local and remote against base.
// For a conflicting field, the side win is used.
func mergeFields(sides [3]map[string]string, win int) fieldMerge {
	var result fieldMerge
	for _, key := range fieldKeys(sides) {
		base, inBase := sides[iBase][key]
		local, inLocal := sides[iLocal][key]
		remote, inRemote := sides[iRemote][key]
		switch {
		case inLocal == inRemote && local == remote, inRemote == inBase && remote == base:
			continue
		case inLocal == inBase && local == base:
			result.fromRemote = append(result.fromRemote, key)
		default:
			result.conflicts++
			if win == iRemote {
				result.fromRemote = append(result.fromRemote, key)
			}
		}
	}
	return result
}

func fieldKeys(sides [3]map[string]string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, side := range sides {
		for key := range side {
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// patch copies the fields in keys from src to dst. Binary references of
// dst and src must already point into the output pool.
func patch(dst, src *gkp.Entry, keys []string) {
	for _, key := range keys {
		prefix, name := splitKey(key)
		switch prefix {
		case fieldString:
			patchValue(dst, src, name)
		case fieldBinary:
			patchBinary(dst, src, name)
		case fieldCustom:
			patchCustom(dst, src, name)
		default:
			patchProperty(dst, src, key)
		}
	}
}

// coversDiff reports whether keys hold every field where local and
// remote differ.
func coversDiff(sides [3]map[string]string, keys []string) bool {
	patched := map[string]bool{}
	for _, key := range keys {
		patched[key] = true
	}
	for _, key := range fieldKeys(sides) {
		localValue, inLocal := sides[iLocal][key]
		remoteValue, inRemote := sides[iRemote][key]
		differs := localValue != remoteValue || inLocal != inRemote
		if differs && !patched[key] {
			return false
		}
	}
	return true
}

// splitKey returns the prefix and the name of a field key. A property
// key has no prefix.
func splitKey(key string) (prefix, name string) {
	for _, prefix := range []string{fieldString, fieldBinary, fieldCustom} {
		if name, ok := strings.CutPrefix(key, prefix); ok {
			return prefix, name
		}
	}
	return "", key
}

func patchValue(dst, src *gkp.Entry, key string) {
	patchSlice(&dst.Values, src.Values, func(value gkp.ValueData) bool { return value.Key == key })
}

func patchBinary(dst, src *gkp.Entry, name string) {
	patchSlice(&dst.Binaries, src.Binaries, func(ref gkp.BinaryReference) bool { return ref.Name == name })
}

func patchCustom(dst, src *gkp.Entry, key string) {
	patchSlice(&dst.CustomData, src.CustomData, func(custom gkp.CustomData) bool { return custom.Key == key })
}

// patchSlice makes the item that match finds in dst the same as in src.
// It removes, replaces or appends the item.
func patchSlice[Item any](dst *[]Item, src []Item, match func(Item) bool) {
	i, j := slices.IndexFunc(*dst, match), slices.IndexFunc(src, match)
	switch {
	case j < 0 && i >= 0:
		*dst = slices.Delete(*dst, i, i+1)
	case j >= 0 && i >= 0:
		(*dst)[i] = src[j]
	case j >= 0:
		*dst = append(*dst, src[j])
	}
}

// properties copy one entry property from src to dst.
var properties = map[string]func(dst, src *gkp.Entry){
	"icon":        func(dst, src *gkp.Entry) { dst.IconID = src.IconID },
	"custom_icon": func(dst, src *gkp.Entry) { dst.CustomIconUUID = src.CustomIconUUID },
	"fg":          func(dst, src *gkp.Entry) { dst.ForegroundColor = src.ForegroundColor },
	"bg":          func(dst, src *gkp.Entry) { dst.BackgroundColor = src.BackgroundColor },
	"url":         func(dst, src *gkp.Entry) { dst.OverrideURL = src.OverrideURL },
	"tags":        func(dst, src *gkp.Entry) { dst.Tags = src.Tags },
	"quality":     func(dst, src *gkp.Entry) { dst.QualityCheck = src.QualityCheck },
	"auto_type":   func(dst, src *gkp.Entry) { dst.AutoType = src.AutoType },
	"unknown":     func(dst, src *gkp.Entry) { dst.Unknown = src.Unknown },
	"expiry": func(dst, src *gkp.Entry) {
		dst.Times.Expires, dst.Times.ExpiryTime = src.Times.Expires, src.Times.ExpiryTime
	},
}

func patchProperty(dst, src *gkp.Entry, key string) {
	if apply, ok := properties[key]; ok {
		apply(dst, src)
	}
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

// keyValue is a sorted key-value pair in a fingerprint.
type keyValue struct {
	Key       string `json:"k"`
	Value     string `json:"v"`
	Protected bool   `json:"p,omitempty"`
}

// entryContent is the part of an entry that a user changes.
// Access times, the location and the history are not in it.
type entryContent struct {
	Icon       int64                `json:"icon"`
	Custom     string               `json:"custom_icon"`
	Foreground string               `json:"fg"`
	Background string               `json:"bg"`
	URL        string               `json:"override_url"`
	Quality    *bool                `json:"quality,omitempty"`
	Tags       string               `json:"tags"`
	Expires    bool                 `json:"expires"`
	Expiry     string               `json:"expiry"`
	Values     []keyValue           `json:"values"`
	Binaries   []keyValue           `json:"binaries"`
	AutoType   gkp.AutoTypeData     `json:"auto_type"`
	Data       []keyValue           `json:"custom_data"`
	Unknown    []gkp.UnknownElement `json:"unknown"`
}

// entryFP returns a hash of the content of e. Binary references in e
// must point into t. checkRefs makes sure of that.
func (tree *tree) entryFP(entry *gkp.Entry) string {
	content := entryContent{
		Icon:       entry.IconID,
		Custom:     hexID(entry.CustomIconUUID),
		Foreground: entry.ForegroundColor,
		Background: entry.BackgroundColor,
		URL:        entry.OverrideURL,
		Tags:       entry.Tags,
		Expires:    entry.Times.Expires.Bool,
		Expiry:     timeKey(entry.Times.ExpiryTime),
		AutoType:   entry.AutoType,
		Data:       customKV(entry.CustomData),
		Unknown:    entry.Unknown,
	}
	if entry.QualityCheck != nil {
		quality := entry.QualityCheck.Bool
		content.Quality = &quality
	}
	for _, value := range entry.Values {
		content.Values = append(content.Values, keyValue{value.Key, value.Value.Content, value.Value.Protected.Bool})
	}
	for _, binary := range entry.Binaries {
		hash := tree.binaries[binary.Value.ID]
		content.Binaries = append(content.Binaries, keyValue{Key: binary.Name, Value: hex.EncodeToString(hash[:])})
	}
	sortKV(content.Values)
	sortKV(content.Binaries)
	return hashJSON(content)
}

// groupContent is the part of a group that a user changes.
type groupContent struct {
	Name     string               `json:"name"`
	Notes    string               `json:"notes"`
	Icon     int64                `json:"icon"`
	Custom   string               `json:"custom_icon"`
	Expires  bool                 `json:"expires"`
	Expiry   string               `json:"expiry"`
	AutoSeq  string               `json:"auto_type_sequence"`
	AutoType *bool                `json:"auto_type"`
	Search   *bool                `json:"search"`
	Tags     string               `json:"tags"`
	Data     []keyValue           `json:"custom_data"`
	Unknown  []gkp.UnknownElement `json:"unknown"`
}

func groupFP(group *gkp.Group) string {
	return hashJSON(groupContent{
		Name:     group.Name,
		Notes:    group.Notes,
		Icon:     group.IconID,
		Custom:   hexID(group.CustomIconUUID),
		Expires:  group.Times.Expires.Bool,
		Expiry:   timeKey(group.Times.ExpiryTime),
		AutoSeq:  group.DefaultAutoTypeSequence,
		AutoType: nullBool(group.EnableAutoType),
		Search:   nullBool(group.EnableSearching),
		Tags:     group.Tags,
		Data:     customKV(group.CustomData),
		Unknown:  group.Unknown,
	})
}

func nullBool(wrapped wrappers.NullableBoolWrapper) *bool {
	if !wrapped.Valid {
		return nil
	}
	value := wrapped.Bool
	return &value
}

func customKV(items []gkp.CustomData) []keyValue {
	out := make([]keyValue, 0, len(items))
	for _, pair := range items {
		out = append(out, keyValue{Key: pair.Key, Value: pair.Value})
	}
	sortKV(out)
	return out
}

func sortKV(pairs []keyValue) {
	slices.SortStableFunc(pairs, func(left, right keyValue) int {
		return cmp.Or(strings.Compare(left.Key, right.Key), strings.Compare(left.Value, right.Value))
	})
}

func timeKey(wrapped *wrappers.TimeWrapper) string {
	if wrapped == nil {
		return ""
	}
	return wrapped.Time.UTC().Format(time.RFC3339)
}

func hashJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		// The types above always marshal. A failure is a programming error.
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// versionKey identifies one version of an entry in a history.
func (tree *tree) versionKey(entry *gkp.Entry) string {
	return timeKey(entry.Times.LastModificationTime) + "/" + tree.entryFP(entry)
}

// checkRefs makes sure that all binary references in t resolve.
func (tree *tree) checkRefs() error {
	for _, node := range tree.entries {
		if err := tree.checkEntryRefs(node.entry); err != nil {
			return err
		}
	}
	return nil
}

func (tree *tree) checkEntryRefs(entry *gkp.Entry) error {
	for _, binary := range entry.Binaries {
		if _, err := tree.binaryHash(binary.Value.ID); err != nil {
			return err
		}
	}
	for _, old := range entry.Histories {
		for i := range old.Entries {
			if err := tree.checkEntryRefs(&old.Entries[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"
)

// Comparison shows the two versions of one conflict to a user.
// It has database content, so it must not go to a log or a report.
type Comparison struct {
	Conflict Conflict `json:"conflict"`
	Local    Version  `json:"local"`
	Remote   Version  `json:"remote"`
	// Fields are the fields that the two versions disagree on.
	Fields []FieldPair `json:"fields"`
}

// Version is one side of a conflict.
type Version struct {
	// Exists is false if this side deleted the object.
	Exists bool   `json:"exists"`
	Name   string `json:"name"`
	// SecretName means that the title is a protected field.
	SecretName bool      `json:"secret_name,omitempty"`
	Group      string    `json:"group"`
	Modified   time.Time `json:"modified"`
}

// FieldPair is one field with its value on both sides.
type FieldPair struct {
	Name   string `json:"name"`
	Local  Value  `json:"local"`
	Remote Value  `json:"remote"`
}

// Value is the value of a field. Secret marks all values that are not
// known to be safe to show.
type Value struct {
	Exists bool   `json:"exists"`
	Secret bool   `json:"secret"`
	Text   string `json:"text"`
}

// Redacted returns the comparison without secret values. It cuts the other
// texts after limit characters. Use it before it leaves the process.
func (comparison Comparison) Redacted(limit int) Comparison {
	fields := make([]FieldPair, len(comparison.Fields))
	for i, field := range comparison.Fields {
		field.Local, field.Remote = field.Local.redacted(limit), field.Remote.redacted(limit)
		field.Name = cut(field.Name, limit)
		fields[i] = field
	}
	comparison.Fields = fields
	// Both sides usually have the same title, so one protection is enough.
	secret := comparison.Local.SecretName || comparison.Remote.SecretName
	comparison.Local = comparison.Local.redacted(secret, limit)
	comparison.Remote = comparison.Remote.redacted(secret, limit)
	return comparison
}

func (version Version) redacted(secret bool, limit int) Version {
	version.SecretName = secret
	if secret {
		version.Name = ""
	}
	version.Name, version.Group = cut(version.Name, limit), cut(version.Group, limit)
	return version
}

func cut(text string, limit int) string {
	if chars := []rune(text); len(chars) > limit {
		return string(chars[:limit]) + "..."
	}
	return text
}

func (value Value) redacted(limit int) Value {
	if value.Secret {
		value.Text = ""
	}
	value.Text = cut(value.Text, limit)
	return value
}

// Names of the group fields in a comparison.
const (
	groupName  = "name"
	groupNotes = "notes"
)

// stringTitle is the KDBX key of the entry title.
const stringTitle = "Title"

// plainFields are safe to show. All other fields can hold a secret.
var plainFields = map[string]bool{
	fieldString + stringTitle: true, fieldString + "UserName": true, fieldString + "URL": true,
	"icon": true, "custom_icon": true, "fg": true, "bg": true, "tags": true,
	"expiry": true, "quality": true, groupName: true,
}

// Related reports if two databases have the same root group. Copies of
// one database have the same root group, and a merge needs it.
func Related(left, right *gkp.Database) bool {
	leftTree, leftErr := newTree(left)
	rightTree, rightErr := newTree(right)
	return leftErr == nil && rightErr == nil && leftTree.root == rightTree.root
}

// Compare returns both versions of each conflict of a merge plan.
func Compare(base, local, remote *gkp.Database, conflicts []Conflict) ([]Comparison, error) {
	var trees [3]*tree
	for i, db := range []*gkp.Database{base, local, remote} {
		tree, err := newTree(db)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sideOf[i], err)
		}
		trees[i] = tree
	}
	result := make([]Comparison, 0, len(conflicts))
	for _, conflict := range conflicts {
		comparison, err := compareOne(trees, conflict)
		if err != nil {
			return nil, err
		}
		result = append(result, comparison)
	}
	return result, nil
}

func compareOne(trees [3]*tree, conflict Conflict) (Comparison, error) {
	comparison := Comparison{Conflict: conflict}
	if conflict.Object == ObjMeta {
		comparison.Local = metaVersion(trees[iLocal])
		comparison.Remote = metaVersion(trees[iRemote])
		return comparison, nil
	}
	raw, err := hex.DecodeString(conflict.UUID)
	if err != nil || len(raw) != len(uuid{}) {
		return comparison, fmt.Errorf("%w: bad uuid %q", ErrResolve, conflict.UUID)
	}
	id := uuid(raw)
	var sides [3]map[string]string
	var versions [3]Version
	for i, tree := range trees {
		versions[i], sides[i] = tree.version(conflict.Object, id)
	}
	comparison.Local, comparison.Remote = versions[iLocal], versions[iRemote]
	comparison.Fields = pairs(sides)
	return comparison, nil
}

func metaVersion(tree *tree) Version {
	meta := tree.db.Content.Meta
	version := Version{Exists: true, Name: meta.DatabaseName}
	version.Modified = dateOf(meta.SettingsChanged)
	return version
}

// version returns an object of the tree and its fields. The fields are
// nil if the tree does not have the object.
func (tree *tree) version(object Object, id uuid) (Version, map[string]string) {
	nodes := tree.entries
	if object == ObjGroup {
		nodes = tree.groups
	}
	node, ok := nodes[id]
	if !ok {
		return Version{}, nil
	}
	version := Version{Exists: true, Group: tree.path(node.parent)}
	if object == ObjGroup {
		version.Name, version.Modified = node.group.Name, modified(node.group.Times)
		return version, groupFields(node.group)
	}
	version.Name, version.Modified = node.entry.GetTitle(), modified(node.entry.Times)
	fields := tree.fields(node.entry)
	version.SecretName = valueOf(fields, fieldString+stringTitle).Secret
	return version, fields
}

func modified(times gkp.TimeData) time.Time { return dateOf(times.LastModificationTime) }

// maxYear is the last year that JSON can have.
const maxYear = 9999

// dateOf returns no date if a device wrote one that JSON cannot have.
func dateOf(wrapper *wrappers.TimeWrapper) time.Time {
	if wrapper == nil {
		return time.Time{}
	}
	date := wrapper.Time.UTC()
	if date.Year() < 0 || date.Year() > maxYear {
		return time.Time{}
	}
	return date
}

func groupFields(group *gkp.Group) map[string]string {
	return map[string]string{groupName: group.Name, groupNotes: group.Notes}
}

// path returns the names of a group and its parents, the root first.
func (tree *tree) path(id uuid) string {
	node, ok := tree.groups[id]
	if !ok {
		return ""
	}
	if id == tree.root {
		return node.group.Name
	}
	return tree.path(node.parent) + "/" + node.group.Name
}

// pairs returns the fields that the two versions disagree on. If one
// side deleted the object, it returns the fields that the other changed.
func pairs(sides [3]map[string]string) []FieldPair {
	var result []FieldPair
	for _, key := range fieldKeys(sides) {
		base := valueOf(sides[iBase], key)
		local, remote := valueOf(sides[iLocal], key), valueOf(sides[iRemote], key)
		if disagree(sides, base, local, remote) {
			result = append(result, FieldPair{Name: fieldName(key), Local: local, Remote: remote})
		}
	}
	return result
}

func disagree(sides [3]map[string]string, base, local, remote Value) bool {
	switch {
	case sides[iLocal] == nil:
		return remote != base
	case sides[iRemote] == nil:
		return local != base
	case sides[iBase] == nil:
		return local != remote
	}
	return local != remote && local != base && remote != base
}

func valueOf(fields map[string]string, key string) Value {
	text, ok := fields[key]
	if !ok {
		return Value{}
	}
	value := Value{Exists: true, Text: text, Secret: !plainFields[key]}
	if strings.HasPrefix(key, fieldString) {
		// A string field has the form "protected:content".
		protected, content, _ := strings.Cut(text, ":")
		value.Text = content
		value.Secret = value.Secret || protected == "true"
	}
	return value
}

// fieldName returns the name of a field key for a user.
func fieldName(key string) string {
	prefix, name := splitKey(key)
	switch prefix {
	case fieldBinary:
		return "attachment " + name
	case fieldCustom:
		return "custom data " + name
	}
	return name
}

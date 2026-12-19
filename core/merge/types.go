// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge

import (
	"errors"
	"time"
)

// Side names one of the three input databases.
type Side string

// The sides of a three-way merge. Both means local and remote agree.
const (
	Base   Side = "base"
	Local  Side = "local"
	Remote Side = "remote"
	Both   Side = "both"
)

// Operation is the type of a change to an entry or a group.
type Operation string

// Change operations, relative to the base database.
const (
	OpAdd    Operation = "add"
	OpModify Operation = "modify"
	OpDelete Operation = "delete"
	OpMove   Operation = "move"
)

// Object is the type of a database object.
type Object string

// Object types.
const (
	ObjEntry Object = "entry"
	ObjGroup Object = "group"
	ObjMeta  Object = "meta"
)

// ConflictKind is the type of a conflict.
type ConflictKind string

// Conflict kinds.
const (
	ModifyModify   ConflictKind = "modify_modify"
	DeleteModify   ConflictKind = "delete_modify"
	AddAdd         ConflictKind = "add_add"
	MoveMove       ConflictKind = "move_move"
	DeleteNonEmpty ConflictKind = "delete_nonempty"
)

// Choice is an explicit resolution of a conflict.
type Choice string

// Choices for a conflict. ChoiceLocal and ChoiceRemote pick one side.
const (
	ChoiceLocal  Choice = "local"
	ChoiceRemote Choice = "remote"
)

// Unresolved is the resolution of a conflict without a choice.
const Unresolved = "unresolved"

// Labels are the names of the sides in the report.
type Labels struct {
	Base   string `json:"base"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

// Options control a merge.
type Options struct {
	// Resolutions maps an object UUID (32 hex digits) to a choice.
	Resolutions map[string]Choice
	// Labels are the side names in the report. Empty fields use defaults.
	Labels Labels
	// Now returns the deletion time of new tombstones. Nil uses time.Now.
	Now func() time.Time
}

// Errors from Merge.
var (
	ErrUnrelated = errors.New("merge: databases have different root groups")
	ErrStructure = errors.New("merge: unsupported database structure")
	ErrResolve   = errors.New("merge: invalid resolution")
)

// Change is one planned change, relative to the base database.
type Change struct {
	Object    Object    `json:"object"`
	UUID      string    `json:"uuid"`
	Operation Operation `json:"op"`
	Source    Side      `json:"source"`
	Group     string    `json:"group,omitempty"`
}

// Conflict is a change that local and remote made in different ways.
type Conflict struct {
	Object     Object       `json:"object"`
	UUID       string       `json:"uuid"`
	Kind       ConflictKind `json:"kind"`
	Resolution string       `json:"resolution"`
	Outcome    string       `json:"outcome"`
}

// Plan is the full result of a merge, without any database content.
type Plan struct {
	Changes   []Change   `json:"changes"`
	Conflicts []Conflict `json:"conflicts"`
}

// Unresolved returns the number of conflicts without a choice.
func (plan Plan) Unresolved() int {
	count := 0
	for _, conflict := range plan.Conflicts {
		if conflict.Resolution == Unresolved {
			count++
		}
	}
	return count
}

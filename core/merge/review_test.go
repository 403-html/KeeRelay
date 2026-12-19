// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// The UUID bytes set the order of the groups in the merge.
const (
	uuidAlpha  = 0x10
	uuidBravo  = 0x20
	uuidLima   = 0x30
	uuidGolf   = 0x40
	laterShift = 2 * time.Hour
)

func newGroup(name string, first byte) gkp.Group {
	group := gkp.NewGroup()
	group.Name = name
	group.UUID = gkp.UUID{first}
	return group
}

func countEntries(group *gkp.Group) int {
	count := len(group.Entries)
	for i := range group.Groups {
		count += countEntries(&group.Groups[i])
	}
	return count
}

func titled(title string) gkp.Entry {
	entry := gkp.NewEntry()
	entry.Values = []gkp.ValueData{{Key: "Title", Value: gkp.V{Content: title}}}
	return entry
}

// cycleBase returns root{L{A}, B{entry}} with the given UUID bytes.
func cycleBase(alphaID, bravoID byte) *gkp.Database {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	root := &base.Content.Root.Groups[0]
	lima, alpha, bravo := newGroup("L", uuidLima), newGroup("A", alphaID), newGroup("B", bravoID)
	bravo.Entries = []gkp.Entry{titled("secret")}
	lima.Groups = []gkp.Group{alpha}
	root.Entries = nil
	root.Groups = []gkp.Group{lima, bravo}
	return base
}

// cycleSides returns the two sides of a cycle. Local moves B into A.
// Remote moves A into B and deletes L.
func cycleSides(t *testing.T, base *gkp.Database) (*gkp.Database, *gkp.Database) {
	t.Helper()
	local, remote := copyDB(t, base), copyDB(t, base)
	localRoot := &local.Content.Root.Groups[0]
	bravo := localRoot.Groups[1]
	localRoot.Groups = localRoot.Groups[:1]
	localRoot.Groups[0].Groups[0].Groups = []gkp.Group{bravo}
	remoteRoot := &remote.Content.Root.Groups[0]
	alpha := remoteRoot.Groups[0].Groups[0]
	remoteRoot.Groups = []gkp.Group{remoteRoot.Groups[1]}
	remoteRoot.Groups[0].Groups = []gkp.Group{alpha}
	return local, remote
}

// TestCycleKeepsSubtree checks that a broken cycle never drops entries,
// for both orders of the group UUIDs.
func TestCycleKeepsSubtree(t *testing.T) {
	for _, order := range [][2]byte{{uuidAlpha, uuidBravo}, {uuidBravo, uuidAlpha}} {
		base := cycleBase(order[0], order[1])
		local, remote := cycleSides(t, base)
		res, err := merge.Merge(base, local, remote, merge.Options{})
		if err != nil {
			t.Fatal(err)
		}
		root := &res.Database.Content.Root.Groups[0]
		if count := countEntries(root); count != 1 {
			t.Fatalf("order %x: merged database has %d entries, want 1", order, count)
		}
		if len(res.Plan.Conflicts) == 0 {
			t.Fatalf("order %x: no conflict for the cycle", order)
		}
	}
}

// TestCycleUndoUsesBaseParent checks that an undone move goes back to
// the base parent, also when the other side deleted that parent.
func TestCycleUndoUsesBaseParent(t *testing.T) {
	base := cycleBase(uuidAlpha, uuidBravo)
	local, remote := cycleSides(t, base)
	res, err := merge.Merge(base, local, remote, merge.Options{})
	if err != nil {
		t.Fatal(err)
	}
	lima := findGroup(&res.Database.Content.Root.Groups[0], "L")
	if lima == nil || len(lima.Groups) != 1 || lima.Groups[0].Name != "A" {
		t.Fatal("group A is not back in its base parent L")
	}
}

func findGroup(group *gkp.Group, name string) *gkp.Group {
	for i := range group.Groups {
		if group.Groups[i].Name == name {
			return &group.Groups[i]
		}
		if found := findGroup(&group.Groups[i], name); found != nil {
			return found
		}
	}
	return nil
}

// TestPatchedEntryGetsMergeTime checks the time of a field-merged entry.
func TestPatchedEntryGetsMergeTime(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	entry := titled("title")
	entry.Values = append(entry.Values, gkp.ValueData{Key: "UserName", Value: gkp.V{Content: "user"}})
	base.Content.Root.Groups[0].Entries = []gkp.Entry{entry}
	local, remote := copyDB(t, base), copyDB(t, base)
	start := time.Now()
	firstEntry(local).Values[0].Value.Content = "title2"
	firstEntry(local).Times.LastModificationTime.Time = start.Add(time.Hour)
	firstEntry(remote).Values[1].Value.Content = "user2"
	firstEntry(remote).Times.LastModificationTime.Time = start.Add(time.Minute)
	now := start.Add(laterShift)
	res, err := merge.Merge(base, local, remote, merge.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if !firstEntry(res.Database).Times.LastModificationTime.Time.Equal(now) {
		t.Error("field-merged entry does not have the merge time")
	}
}

// TestDeleteNonEmptyResolves checks that a reported conflict accepts a choice.
func TestDeleteNonEmptyResolves(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	local, remote := copyDB(t, base), copyDB(t, base)
	local.Content.Root.Groups[0].Groups = nil
	remote.Content.Root.Groups[0].Groups[0].Entries = []gkp.Entry{gkp.NewEntry()}
	res, err := merge.Merge(base, local, remote, merge.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Plan.Conflicts) == 0 {
		t.Fatal("no conflict for a deleted group with a new entry")
	}
	id := res.Plan.Conflicts[0].UUID
	for _, choice := range []merge.Choice{merge.ChoiceLocal, merge.ChoiceRemote} {
		opts := merge.Options{Resolutions: map[string]merge.Choice{id: choice}}
		if _, err := merge.Merge(base, local, remote, opts); err != nil {
			t.Errorf("choice %s: %v", choice, err)
		}
	}
}

// TestMoveKeepsLocationTime checks LocationChanged after a move and an edit.
// Remote moves the entry. Local edits it.
func TestMoveKeepsLocationTime(t *testing.T) {
	base := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{newGroup("G", uuidGolf)}
	base.Content.Root.Groups[0].Entries = []gkp.Entry{titled("title")}
	local, remote := copyDB(t, base), copyDB(t, base)
	firstEntry(local).Values[0].Value.Content = "title2"
	remoteRoot := &remote.Content.Root.Groups[0]
	moved := remoteRoot.Entries[0]
	moved.Times.LocationChanged.Time = time.Now().Add(time.Hour).Truncate(time.Second)
	remoteRoot.Entries = nil
	remoteRoot.Groups[0].Entries = []gkp.Entry{moved}
	res, err := merge.Merge(base, local, remote, merge.Options{})
	if err != nil {
		t.Fatal(err)
	}
	merged := &res.Database.Content.Root.Groups[0].Groups[0].Entries[0]
	if !merged.Times.LocationChanged.Time.Equal(moved.Times.LocationChanged.Time) {
		t.Error("LocationChanged is not the time of the move")
	}
}

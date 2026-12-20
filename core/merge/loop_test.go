// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package merge_test

import (
	"encoding/hex"
	"errors"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// Group UUIDs of the loop. The order of the UUIDs selects the move that
// the merge undoes.
const (
	uuidLoopBravo   = 0x01
	uuidLoopCharlie = 0x05
	uuidLoopAlfa    = 0x09
)

// loop returns versions where both sides move groups into a loop.
func loop(t *testing.T) (base, local, remote *gkp.Database) {
	t.Helper()
	alfa, bravo := newGroup("A", uuidLoopAlfa), newGroup("B", uuidLoopBravo)
	charlie := newGroup("C", uuidLoopCharlie)
	base = gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	base.Content.Root.Groups[0].Groups = []gkp.Group{alfa, bravo, charlie}
	local, remote = copyDB(t, base), copyDB(t, base)
	inBravo, inAlfa, inCharlie := bravo, alfa, charlie
	inBravo.Groups = []gkp.Group{alfa}
	local.Content.Root.Groups[0].Groups = []gkp.Group{inBravo, charlie}
	inAlfa.Groups = []gkp.Group{bravo}
	inCharlie.Groups = []gkp.Group{inAlfa}
	remote.Content.Root.Groups[0].Groups = []gkp.Group{inCharlie}
	return base, local, remote
}

// TestChoicesInALoop checks that each choice for a loop of groups works,
// also if one choice ends the conflict of the other group.
func TestChoicesInALoop(t *testing.T) {
	base, local, remote := loop(t)
	plan := mustMerge(t, base, local, remote).Plan
	if len(plan.Conflicts) != 2 {
		t.Fatalf("conflicts %+v, want 2", plan.Conflicts)
	}
	both := []merge.Choice{merge.ChoiceLocal, merge.ChoiceRemote}
	for _, first := range both {
		for _, second := range both {
			choices := map[string]merge.Choice{
				plan.Conflicts[0].UUID: first, plan.Conflicts[1].UUID: second,
			}
			res, err := merge.Merge(base, local, remote, merge.Options{Resolutions: choices})
			if err != nil {
				t.Errorf("%s and %s: %v", first, second, err)
				continue
			}
			for _, conflict := range res.Plan.Conflicts {
				if conflict.Resolution == merge.Unresolved {
					t.Errorf("%s and %s: a conflict stays open", first, second)
				}
			}
		}
	}
	charlie := newGroup("C", uuidLoopCharlie).UUID
	_, err := merge.Merge(base, local, remote, merge.Options{
		Resolutions: map[string]merge.Choice{hex.EncodeToString(charlie[:]): merge.ChoiceLocal},
	})
	if !errors.Is(err, merge.ErrResolve) {
		t.Errorf("error %v for a group without a conflict", err)
	}
}

func TestRelated(t *testing.T) {
	one := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	two := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	broken := copyDB(t, one)
	broken.Content.Root.Groups = nil
	if !merge.Related(one, copyDB(t, one)) || merge.Related(one, two) ||
		merge.Related(one, broken) || merge.Related(broken, one) || merge.Related(broken, broken) {
		t.Fatal("Related() is wrong")
	}
}

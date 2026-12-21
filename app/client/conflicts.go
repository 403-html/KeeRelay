// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	"fmt"
	"maps"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// Conflicts returns both versions of each stored conflict. The result
// has decrypted content, so the caller must only show it to the user.
// After that, Resolve accepts choices for these conflicts.
func (service Service) Conflicts() ([]merge.Comparison, error) {
	var result []merge.Comparison
	err := service.ShowConflicts(func(items []merge.Comparison) error { result = items; return nil })
	return result, err
}

// ShowConflicts gives both versions of each conflict to show. The user can
// select a version only if show returns no error.
func (service Service) ShowConflicts(show func(items []merge.Comparison) error) error {
	state, data, err := service.conflict()
	if err != nil {
		return err
	}
	base, err := service.States.Snapshot(state.Base.SHA256)
	if err != nil {
		return err
	}
	remote, err := service.States.Snapshot(state.Conflict.Remote.SHA256)
	if err != nil {
		return err
	}
	dbs, err := newOpened(service.Databases).versions(data, base, remote, state.Base, state.Conflict.Remote)
	if err != nil {
		return err
	}
	comparisons, err := merge.Compare(dbs.base, dbs.local, dbs.remote, state.Conflict.Items)
	if err != nil {
		return err
	}
	if err := show(comparisons); err != nil {
		return err
	}
	conflict := *state.Conflict
	conflict.Shown = true
	state.Conflict = &conflict
	return service.States.Save(state)
}

// Resolve stores choices for conflicts. It returns the conflict with all
// choices so far. The next sync does the merge.
func (service Service) Resolve(choices map[string]merge.Choice) (replica.Conflict, error) {
	state, _, err := service.conflict()
	if err != nil {
		return replica.Conflict{}, err
	}
	conflict := *state.Conflict
	if !conflict.Shown {
		// A background sync possibly found new conflicts in the meantime.
		return conflict, replica.ErrNotShown
	}
	merged := map[string]merge.Choice{}
	maps.Copy(merged, conflict.Choices)
	for key, choice := range choices {
		if !conflict.Has(key) {
			return conflict, fmt.Errorf("%w: %s", replica.ErrNoConflict, key)
		}
		if choice != merge.ChoiceLocal && choice != merge.ChoiceRemote {
			return conflict, fmt.Errorf("%w: bad choice %q for %s", merge.ErrResolve, choice, key)
		}
		merged[key] = choice
	}
	conflict.Choices = merged
	state.Conflict = &conflict
	return conflict, service.States.Save(state)
}

// conflict loads the stored conflict and the local database. It returns
// replica.ErrOutdated if the local database changed after the conflict.
func (service Service) conflict() (replica.State, []byte, error) {
	state, err := service.States.Load()
	if err != nil {
		return state, nil, err
	}
	if state.Conflict == nil {
		return state, nil, replica.ErrNoConflict
	}
	data, err := service.Files.Read(service.Database)
	if err != nil {
		return state, nil, err
	}
	if vault.Sum(data) != state.Conflict.LocalSHA256 {
		return state, nil, replica.ErrOutdated
	}
	return state, data, nil
}

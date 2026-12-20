// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"os"
	"path/filepath"
	"testing"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// historyHas reports if the history of an entry has a password.
func historyHas(dev *device, title, secret string) bool {
	root := dev.open().Content.Root.Groups[0]
	for i := range root.Entries {
		if root.Entries[i].GetTitle() != title {
			continue
		}
		for _, history := range root.Entries[i].Histories {
			for j := range history.Entries {
				if history.Entries[j].GetPassword() == secret {
					return true
				}
			}
		}
	}
	return false
}

// TestConflictWaits checks that a conflict changes nothing, survives a
// restart and needs no password until all choices are there.
func TestConflictWaits(t *testing.T) {
	home, _ := diverge(t)
	before := vault.Sum(home.bytes())
	result := home.sync()
	wantOps(t, result)
	if result.Conflict == nil || len(result.Conflict.Items) != 1 || len(home.asked) != 1 {
		t.Fatalf("result %+v, questions %v", result, home.asked)
	}
	home.restart()
	if result := home.sync(); result.Conflict == nil || len(home.asked) != 0 {
		t.Fatalf("after a restart: %+v, questions %v", result, home.asked)
	}
	latest, err := home.remote.server.Latest()
	must(t, err)
	if latest.Number != 2 || vault.Sum(home.bytes()) != before || home.state().Base.Revision != 1 {
		t.Fatal("an unresolved conflict changed a database or the base")
	}
}

// TestResolve checks both choices. The other version goes into the
// history and the other changes stay.
func TestResolve(t *testing.T) {
	for choice, want := range map[merge.Choice][2]string{
		merge.ChoiceLocal:  {"home-pass", "travel-pass"},
		merge.ChoiceRemote: {"travel-pass", "home-pass"},
	} {
		home, travel := diverge(t)
		travel.edit(add("shop"))
		travel.sync()
		home.edit(add("bank"))
		home.sync()
		home.resolveAll(choice)
		home.restart()
		downloads := home.remote.calls["download"]
		wantOps(t, home.sync(), replica.Merge, replica.Upload)
		if home.remote.calls["download"] != downloads {
			t.Errorf("%s: the sync did not use the stored snapshot", choice)
		}
		travel.sync()
		for _, dev := range []*device{home, travel} {
			if dev.field("wiki", "Password") != want[0] || !historyHas(dev, "wiki", want[1]) {
				t.Errorf("%s: wrong password or no rejected version in the history", choice)
			}
			if dev.field("shop", "Title") == "" || dev.field("bank", "Title") == "" {
				t.Errorf("%s: a change without a conflict is lost", choice)
			}
		}
		if home.state().Conflict != nil {
			t.Errorf("%s: the conflict stays after the merge", choice)
		}
	}
}

func TestDeleteConflict(t *testing.T) {
	for choice, want := range map[merge.Choice]string{merge.ChoiceLocal: "", merge.ChoiceRemote: "wiki"} {
		home, travel := pair(t)
		travel.edit(set("wiki", "Password", "travel-pass"))
		travel.sync()
		home.edit(remove("wiki"))
		home.sync()
		home.resolveAll(choice)
		home.sync()
		if got := home.field("wiki", "Title"); got != want {
			t.Errorf("%s: title %q, want %q", choice, got, want)
		}
	}
}

// TestChoicesEndWithAChange checks that a new version on either side
// drops the choices and finds the conflicts again.
func TestChoicesEndWithAChange(t *testing.T) {
	for name, change := range map[string]func(home, travel *device){
		"local":  func(home, _ *device) { home.edit(add("shop")) },
		"remote": func(_, travel *device) { travel.edit(add("shop")); travel.sync() },
	} {
		home, travel := diverge(t)
		if result := home.sync(); result.Dropped {
			t.Fatalf("%s: dropped choices before there were any", name)
		}
		home.resolveAll(merge.ChoiceRemote)
		change(home, travel)
		result := home.sync()
		if !result.Dropped || result.Conflict == nil || len(result.Conflict.Open()) != 1 {
			t.Fatalf("%s: result %+v, want a new conflict without choices", name, result)
		}
		change(home, travel)
		if result := home.sync(); result.Dropped || result.Conflict == nil {
			t.Fatalf("%s: dropped choices that were not there", name)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	home, _ := diverge(t)
	_, err := home.service.Resolve(nil)
	wantErr(t, err, replica.ErrNoConflict)
	home.sync()
	_, err = home.service.Resolve(nil)
	wantErr(t, err, replica.ErrNotShown)
	_, err = home.service.Conflicts()
	must(t, err)
	_, err = home.service.Resolve(map[string]merge.Choice{"00": merge.ChoiceLocal})
	wantErr(t, err, replica.ErrNoConflict)
	_, err = home.service.Resolve(map[string]merge.Choice{home.state().Conflict.Open()[0]: "both"})
	wantErr(t, err, merge.ErrResolve)
	home.edit(add("shop"))
	_, err = home.service.Resolve(nil)
	wantErr(t, err, replica.ErrOutdated)
	_, err = home.service.Conflicts()
	wantErr(t, err, replica.ErrOutdated)
	must(t, os.Remove(home.path))
	_, err = home.service.Resolve(nil)
	wantErr(t, err, replica.ErrMissing)
}

// TestChoiceWithoutConflict stores a choice that the merge does not know.
func TestChoiceWithoutConflict(t *testing.T) {
	home, _ := diverge(t)
	home.sync()
	state := home.state()
	state.Conflict.Choices["00000000000000000000000000000001"] = merge.ChoiceLocal
	state.Conflict.Choices[state.Conflict.Open()[0]] = merge.ChoiceLocal
	must(t, home.store.Save(state))
	result := home.sync()
	if !result.Dropped || result.Conflict == nil || len(result.Conflict.Open()) != 1 {
		t.Fatalf("result %+v, want the conflict again", result)
	}
}

func TestShowConflicts(t *testing.T) {
	home, _ := diverge(t)
	home.sync()
	items, err := home.service.Conflicts()
	must(t, err)
	if len(items) != 1 || items[0].Local.Name != "wiki" || len(items[0].Fields) != 1 {
		t.Fatalf("comparisons %+v", items)
	}
	field := items[0].Fields[0]
	if field.Name != "Password" || !field.Local.Secret || field.Local.Text != "home-pass" || field.Remote.Text != "travel-pass" {
		t.Fatalf("field %+v", field)
	}
	home.restart()
	home.password = "wrong"
	_, err = home.service.Conflicts()
	wantErr(t, err, replica.ErrCredentials)
	conflict := home.state().Conflict
	must(t, os.Remove(filepath.Join(home.store.Dir, "snapshots", conflict.Remote.SHA256+".kdbx")))
	_, err = home.service.Conflicts()
	wantErr(t, err, replica.ErrBaseLost)
	must(t, os.Remove(filepath.Join(home.store.Dir, "snapshots", home.state().Base.SHA256+".kdbx")))
	_, err = home.service.Conflicts()
	wantErr(t, err, replica.ErrBaseLost)
}

// TestKeptGroup deletes a group on one side and adds an entry to it on
// the other side. The group stays, and the user has no choice to make.
func TestKeptGroup(t *testing.T) {
	home, travel := pair(t)
	home.edit(func(root *gkp.Group) {
		group := gkp.NewGroup()
		group.Name = "work"
		root.Groups = append(root.Groups, group)
	})
	home.sync()
	travel.sync()
	travel.edit(func(root *gkp.Group) { root.Groups = nil })
	travel.sync()
	home.edit(func(root *gkp.Group) { add("jira")(&root.Groups[0]) })
	result := home.sync()
	wantOps(t, result, replica.Merge, replica.Upload)
	if len(result.Plan.Conflicts) != 1 || result.Plan.Conflicts[0].Kind != merge.DeleteNonEmpty {
		t.Fatalf("conflicts %+v", result.Plan.Conflicts)
	}
}

// crash fails each replacement of the local file, before or after it.
type crash struct {
	dbfile.Store
	after bool
}

func (crash crash) Replace(replacement replica.Replacement) error {
	if crash.after {
		if err := crash.Store.Replace(replacement); err != nil {
			return err
		}
	}
	return errBroken
}

// TestCrashDuringMerge checks that a resolved merge does not ask again
// after a crash on either side of the replacement.
func TestCrashDuringMerge(t *testing.T) {
	for _, after := range []bool{false, true} {
		home, _ := diverge(t)
		home.sync()
		home.resolveAll(merge.ChoiceLocal)
		home.service.Files = crash{dbfile.Store{Backups: filepath.Join(home.dir, "backups")}, after}
		home.syncErr(errBroken)
		home.restart()
		result := home.sync()
		if result.Conflict != nil || result.Base.Revision != 3 || home.field("wiki", "Password") != "home-pass" {
			t.Fatalf("replaced %v: result %+v", after, result)
		}
		if after && len(home.asked) != 0 {
			t.Fatal("the sync merged a second time")
		}
	}
}

// TestCrashDuringDownload stops after the replacement of the file.
func TestCrashDuringDownload(t *testing.T) {
	home, travel := pair(t)
	travel.edit(add("shop"))
	travel.sync()
	home.service.Files = crash{dbfile.Store{Backups: filepath.Join(home.dir, "backups")}, true}
	home.syncErr(errBroken)
	home.restart()
	wantOps(t, home.sync())
	if home.state().Base.Revision != 2 {
		t.Fatal("the sync did not adopt the downloaded revision")
	}
}

// TestLostBase damages the snapshot of the common ancestor.
func TestLostBase(t *testing.T) {
	damage := func(dev *device) {
		path := filepath.Join(dev.store.Dir, "snapshots", dev.state().Base.SHA256+".kdbx")
		must(dev.t, os.WriteFile(path, []byte("junk"), fileMode))
	}
	home, travel := pair(t)
	travel.edit(add("shop"))
	travel.sync()
	home.edit(add("bank"))
	damage(home)
	wantOps(t, home.sync(), replica.Merge, replica.Upload)

	home, _ = diverge(t)
	damage(home)
	first := true
	home.remote.before["download"] = func() error {
		// The first download is the latest revision, the second the base.
		if first {
			first = false
			return nil
		}
		return vault.ErrNotFound
	}
	before := vault.Sum(home.bytes())
	home.syncErr(replica.ErrBaseLost)
	if vault.Sum(home.bytes()) != before {
		t.Fatal("a merge without a base changed the local database")
	}
}

// TestBothChangeTheKey checks that the merge does not select a key.
func TestBothChangeTheKey(t *testing.T) {
	home, travel := pair(t)
	keys := map[string]string{
		"local database": "home-key", "remote revision 2": "travel-key", "common ancestor, revision 1": password,
	}
	for dev, key := range map[*device]string{home: "home-key", travel: "travel-key"} {
		db := dev.open()
		db.Credentials = gkp.NewPasswordCredentials(key)
		must(t, kdbxfile.Save(db, dev.path))
		dev.password = key
	}
	travel.sync()
	home.service.Databases = &kdbxfile.Unlocker{Ask: func(label string, _ int) ([]*gkp.DBCredentials, error) {
		return []*gkp.DBCredentials{gkp.NewPasswordCredentials(keys[label])}, nil
	}}
	home.syncErr(replica.ErrKeys)
}

// TestNotShown needs versions that the user really got.
func TestNotShown(t *testing.T) {
	home, _ := diverge(t)
	home.sync()
	wantErr(t, home.service.ShowConflicts(func([]merge.Comparison) error { return errBroken }), errBroken)
	if home.state().Conflict.Shown {
		t.Error("the conflict counts as shown")
	}
}

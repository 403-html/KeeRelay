// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package app_test

import (
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

func setField(title, key, value string) edit {
	return func(db *gkp.Database) { modify(db, title, key, value, baseTime.Add(time.Minute)) }
}

func both(edits ...edit) edit {
	return func(db *gkp.Database) {
		for _, change := range edits {
			change(db)
		}
	}
}

func TestDifferentFieldsAutoMerge(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, setField("YouTube", "URL", "https://travel"))
	env.edit(env.home, setField("YouTube", "Password", "home-pass"))
	rep, db := env.merge(merge.Options{})
	youtube := find(db, "YouTube")
	checkValues(t, youtube, map[string]string{"URL": "https://travel", "Password": "home-pass"})
	if len(rep.Conflicts) != 0 || rep.Changes[0].Source != merge.Both {
		t.Fatalf("report %+v", rep)
	}
	if !inHistory(youtube, "yt-pass") || !inHistory(youtube, "home-pass") {
		t.Fatal("history misses the base or the home version")
	}
}

func TestSameFieldConflictMergesOtherFields(t *testing.T) {
	base := newBase(t)
	id := hexUUID(find(base, "YouTube"))
	env := newEnv(t, base)
	env.edit(env.travel, both(setField("YouTube", "Password", "t1"),
		setField("YouTube", "URL", "https://travel")))
	env.edit(env.home, both(setField("YouTube", "Password", "h1"),
		setField("YouTube", "Notes", "home notes")))
	rep, db := env.merge(merge.Options{})
	checkValues(t, find(db, "YouTube"), map[string]string{
		"Password": "h1", "URL": "https://travel", "Notes": "home notes"})
	checkConflicts(t, rep, merge.ModifyModify)
	rep, db = env.merge(merge.Options{Resolutions: map[string]merge.Choice{id: merge.ChoiceRemote}})
	checkValues(t, find(db, "YouTube"), map[string]string{
		"Password": "t1", "URL": "https://travel", "Notes": "home notes"})
	if rep.Summary.Unresolved != 0 {
		t.Fatal("conflict is not resolved")
	}
}

func TestAttachmentAndFieldAutoMerge(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, func(db *gkp.Database) {
		modify(db, "GitHub", "UserName", "tim2", baseTime.Add(time.Minute))
		github := find(db, "GitHub")
		bin := db.AddBinary([]byte("travel file"))
		github.Binaries = append(github.Binaries, bin.CreateReference("travel.txt"))
	})
	env.edit(env.home, func(db *gkp.Database) {
		modify(db, "GitHub", "Notes", "home notes", baseTime.Add(2*time.Minute))
		github := find(db, "GitHub")
		github.Values = append(github.Values[:6], github.Values[7:]...)
	})
	rep, db := env.merge(merge.Options{})
	github := find(db, "GitHub")
	checkValues(t, github, map[string]string{"UserName": "tim2", "Notes": "home notes"})
	if github.Get("Recovery PIN") != nil {
		t.Fatal("removed field is back")
	}
	checkAttachment(t, db, github, "travel.txt", "travel file")
	checkAttachment(t, db, github, "id_ed25519.pub", "ssh-ed25519 AAAA attachment bytes")
	if len(rep.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", rep.Conflicts)
	}
	if !github.Times.LastModificationTime.Time.After(baseTime.Add(2 * time.Minute)) {
		t.Fatal("modification time is not newer than both sides")
	}
}

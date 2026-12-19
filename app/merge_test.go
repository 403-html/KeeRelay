// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package app_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app"
	"github.com/403-html/keerelay/core/merge"
)

type edit func(db *gkp.Database)

func modifyPass(title, value string) edit {
	return func(db *gkp.Database) { modify(db, title, "Password", value, baseTime.Add(time.Minute)) }
}

func deleteEntry(title string) edit {
	return func(db *gkp.Database) { remove(db, title, baseTime.Add(time.Minute)) }
}

// TestMergeRules covers the merge rules table. Home is local.
// Travel is remote.
func TestMergeRules(t *testing.T) {
	cases := []struct {
		name         string
		travel, home edit
		ytPass       string
		ytGone       bool
		wikiPass     string
		conflict     merge.ConflictKind
	}{
		{"modify different entries", modifyPass("YouTube", "t1"),
			modifyPass("Wikipedia", "h1"), "t1", false, "h1", ""},
		{"modify one side", modifyPass("YouTube", "t1"), nil,
			"t1", false, "wiki-pass", ""},
		{"delete unchanged", deleteEntry("YouTube"), nil,
			"", true, "wiki-pass", ""},
		{"delete both", deleteEntry("YouTube"), deleteEntry("YouTube"),
			"", true, "wiki-pass", ""},
		{"identical modification", modifyPass("YouTube", "same"),
			modifyPass("YouTube", "same"), "same", false, "wiki-pass", ""},
		{"different passwords", modifyPass("YouTube", "t1"),
			modifyPass("YouTube", "h1"), "h1", false, "wiki-pass", merge.ModifyModify},
		{"delete and modify", deleteEntry("YouTube"),
			modifyPass("YouTube", "h1"), "h1", false, "wiki-pass", merge.DeleteModify},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			env := newEnv(t, newBase(t))
			env.edit(env.travel, testCase.travel)
			env.edit(env.home, testCase.home)
			rep, db := env.merge(merge.Options{})
			checkRule(t, db, rep, testCase.ytPass, testCase.ytGone, testCase.wikiPass, testCase.conflict)
		})
	}
}

func checkRule(t *testing.T, db *gkp.Database, rep *merge.Report,
	ytPass string, ytGone bool, wikiPass string, kind merge.ConflictKind) {
	t.Helper()
	youtube := find(db, "YouTube")
	switch {
	case ytGone && youtube != nil:
		t.Fatal("YouTube is not deleted")
	case !ytGone && (youtube == nil || youtube.GetPassword() != ytPass):
		t.Fatalf("YouTube password is wrong, want %q", ytPass)
	}
	if got := find(db, "Wikipedia").GetPassword(); got != wikiPass {
		t.Fatalf("Wikipedia password %q, want %q", got, wikiPass)
	}
	checkConflicts(t, rep, kind)
}

// checkConflicts wants no conflict for an empty kind, else one of kind.
func checkConflicts(t *testing.T, rep *merge.Report, kind merge.ConflictKind) {
	t.Helper()
	switch {
	case kind == "" && len(rep.Conflicts) != 0:
		t.Fatalf("unexpected conflicts: %+v", rep.Conflicts)
	case kind == "":
	case len(rep.Conflicts) != 1 || rep.Conflicts[0].Kind != kind:
		t.Fatalf("conflicts %+v, want one %s", rep.Conflicts, kind)
	case rep.Summary.Unresolved != 1:
		t.Fatalf("unresolved %d, want 1", rep.Summary.Unresolved)
	}
}

func TestConflictKeepsOtherVersionInHistory(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("YouTube", "t1"))
	env.edit(env.home, modifyPass("YouTube", "h1"))
	_, db := env.merge(merge.Options{})
	if !inHistory(find(db, "YouTube"), "t1") {
		t.Fatal("travel version is not in the history")
	}
}

func TestExplicitResolution(t *testing.T) {
	base := newBase(t)
	id := hexUUID(find(base, "YouTube"))
	env := newEnv(t, base)
	env.edit(env.travel, modifyPass("YouTube", "t1"))
	env.edit(env.home, modifyPass("YouTube", "h1"))
	rep, db := env.merge(merge.Options{Resolutions: map[string]merge.Choice{id: merge.ChoiceRemote}})
	youtube := find(db, "YouTube")
	if got := youtube.GetPassword(); got != "t1" {
		t.Fatalf("password %q, want t1", got)
	}
	if !inHistory(youtube, "h1") || inHistory(youtube, "t1") {
		t.Fatal("history must have the local version and not the current version")
	}
	if rep.Summary.Unresolved != 0 || rep.Conflicts[0].Resolution != "remote" {
		t.Fatalf("conflict not resolved: %+v", rep.Conflicts)
	}
	if !inHistory(find(db, "YouTube"), "h1") {
		t.Fatal("home version is not in the history")
	}
}

func TestResolveDeleteWins(t *testing.T) {
	base := newBase(t)
	id := hexUUID(find(base, "YouTube"))
	env := newEnv(t, base)
	env.edit(env.travel, deleteEntry("YouTube"))
	env.edit(env.home, modifyPass("YouTube", "h1"))
	_, db := env.merge(merge.Options{Resolutions: map[string]merge.Choice{id: merge.ChoiceRemote}})
	if find(db, "YouTube") != nil {
		t.Fatal("YouTube is not deleted")
	}
}

func TestUnknownResolutionFails(t *testing.T) {
	base := newBase(t)
	id := hexUUID(find(base, "YouTube"))
	env := newEnv(t, base)
	_, err := mergeFiles(app.Paths{Base: env.base, Local: env.home,
		Remote: env.travel, Out: env.out, Report: env.report}, creds(),
		merge.Options{Resolutions: map[string]merge.Choice{id: merge.ChoiceLocal}})
	if !errors.Is(err, merge.ErrResolve) {
		t.Fatalf("err %v, want ErrResolve", err)
	}
}

func TestIndependentAdditions(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, func(db *gkp.Database) {
		group := &db.Content.Root.Groups[0]
		group.Entries = append(group.Entries, newEntry("Hotel", "tim", "hotel"))
	})
	env.edit(env.home, func(db *gkp.Database) {
		group := findGroup(db, "Work")
		group.Entries = append(group.Entries, newEntry("Bank", "tim", "bank"))
	})
	rep, db := env.merge(merge.Options{})
	if find(db, "Hotel") == nil || find(db, "Bank") == nil {
		t.Fatal("an addition is missing")
	}
	if findGroup(db, "Work").Entries[1].GetTitle() != "Bank" {
		t.Fatal("Bank is not in Work")
	}
	if rep.Summary.Added != 2 || len(rep.Conflicts) != 0 {
		t.Fatalf("summary %+v", rep.Summary)
	}
}

func TestDeletionWritesTombstone(t *testing.T) {
	base := newBase(t)
	youtube := find(base, "YouTube").UUID
	env := newEnv(t, base)
	env.edit(env.travel, func(db *gkp.Database) {
		remove(db, "YouTube", baseTime)
		db.Content.Root.DeletedObjects = nil
	})
	_, db := env.merge(merge.Options{})
	for _, deleted := range db.Content.Root.DeletedObjects {
		if deleted.UUID == youtube {
			return
		}
	}
	t.Fatal("no tombstone for YouTube")
}

func TestMoveAndModify(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, func(db *gkp.Database) {
		root := &db.Content.Root.Groups[0]
		youtube := *find(db, "YouTube")
		root.Entries = root.Entries[1:]
		group := findGroup(db, "Work")
		group.Entries = append(group.Entries, youtube)
	})
	env.edit(env.home, modifyPass("YouTube", "h1"))
	rep, db := env.merge(merge.Options{})
	work := findGroup(db, "Work")
	if len(work.Entries) != 2 || work.Entries[1].GetPassword() != "h1" {
		t.Fatal("YouTube is not moved and modified")
	}
	if len(rep.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", rep.Conflicts)
	}
}

func TestDeletedGroupWithNewEntryIsKept(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.home, func(db *gkp.Database) {
		db.Content.Root.Groups[0].Groups = nil
	})
	env.edit(env.travel, func(db *gkp.Database) {
		group := findGroup(db, "Work")
		group.Entries = append(group.Entries, newEntry("VPN", "tim", "vpn"))
	})
	rep, db := env.merge(merge.Options{})
	if find(db, "VPN") == nil || findGroup(db, "Work") == nil {
		t.Fatal("group with the new entry is lost")
	}
	if find(db, "Jira") != nil {
		t.Fatal("Jira is not deleted")
	}
	if !hasConflict(rep, merge.DeleteNonEmpty) {
		t.Fatalf("conflicts %+v", rep.Conflicts)
	}
}

func TestPreservesHistory(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("GitHub", "t1"))
	_, db := env.merge(merge.Options{})
	github := find(db, "GitHub")
	for _, pass := range []string{"old-pass-1", "old-pass-2", "gh-pass"} {
		if !inHistory(github, pass) {
			t.Fatalf("history has no version with %q", pass)
		}
	}
}

func TestPreservesFieldsAndAttachments(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, func(db *gkp.Database) {
		modify(db, "GitHub", "UserName", "tim2", baseTime.Add(time.Minute))
		github := find(db, "GitHub")
		bin := db.AddBinary([]byte("second attachment"))
		github.Binaries = append(github.Binaries, bin.CreateReference("notes.txt"))
	})
	env.edit(env.home, modifyPass("YouTube", "h1"))
	_, db := env.merge(merge.Options{})
	github := find(db, "GitHub")
	checkValues(t, github, map[string]string{
		"UserName": "tim2", "Notes": "notes for GitHub", "Recovery PIN": "1234",
		"otp": "otpauth://totp/GitHub:tim?secret=JBSWY3DPEHPK3PXP",
	})
	if !github.Get("otp").Value.Protected.Bool {
		t.Fatal("otp is not protected")
	}
	checkAttachment(t, db, github, "id_ed25519.pub", "ssh-ed25519 AAAA attachment bytes")
	checkAttachment(t, db, github, "notes.txt", "second attachment")
	if len(github.CustomData) != 1 || github.CustomData[0].Key != "KPXC_BROWSER" {
		t.Fatal("entry custom data is lost")
	}
	if len(github.Unknown) != 1 || github.Unknown[0].XMLName.Local != "FutureField" {
		t.Fatal("unknown entry element is lost")
	}
}

func TestPreservesSettings(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, func(db *gkp.Database) { db.Content.Meta.DatabaseName = "Vault 2" })
	_, db := env.merge(merge.Options{})
	meta := db.Content.Meta
	if meta.DatabaseName != "Vault 2" || meta.HistoryMaxItems != 10 {
		t.Fatalf("settings lost: name %q, history %d", meta.DatabaseName, meta.HistoryMaxItems)
	}
	if len(meta.CustomData) != 1 || meta.CustomData[0].Value != "1" {
		t.Fatal("meta custom data is lost")
	}
	if len(meta.Unknown) != 1 || meta.Unknown[0].InnerXML != "keep me" {
		t.Fatal("unknown meta element is lost")
	}
}

func TestDeterministicPlan(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("YouTube", "t1"))
	env.edit(env.home, func(db *gkp.Database) {
		modifyPass("YouTube", "h1")(db)
		remove(db, "Wikipedia", baseTime)
	})
	env.merge(merge.Options{})
	first := readFile(t, env.report)
	for range 3 {
		env.merge(merge.Options{})
		if !bytes.Equal(first, readFile(t, env.report)) {
			t.Fatal("report differs between runs")
		}
	}
}

func TestLeavesInputsUntouched(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("YouTube", "t1"))
	env.edit(env.home, deleteEntry("Wikipedia"))
	before := hashes(t, env.base, env.home, env.travel)
	env.merge(merge.Options{})
	if before != hashes(t, env.base, env.home, env.travel) {
		t.Fatal("an input file changed")
	}
	_, err := mergeFiles(app.Paths{Base: env.base, Local: env.home,
		Remote: env.travel, Out: env.home, Report: env.report}, creds(), merge.Options{})
	if !errors.Is(err, atomicfile.ErrSameFile) {
		t.Fatalf("err %v, want ErrSameFile", err)
	}
}

func TestReportHasNoSecrets(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("YouTube", "secret-travel"))
	env.edit(env.home, modifyPass("YouTube", "secret-home"))
	env.merge(merge.Options{})
	rep := string(readFile(t, env.report))
	for _, secret := range []string{"secret", "YouTube", "tim", "otpauth", "notes"} {
		if strings.Contains(rep, secret) {
			t.Fatalf("report contains %q", secret)
		}
	}
}

func TestKDBX3(t *testing.T) {
	env := newEnv(t, newBase(t, gkp.WithDatabaseKDBXVersion3()))
	env.edit(env.travel, modifyPass("YouTube", "t1"))
	env.edit(env.home, modifyPass("Wikipedia", "h1"))
	_, db := env.merge(merge.Options{})
	if find(db, "YouTube").GetPassword() != "t1" || find(db, "Wikipedia").GetPassword() != "h1" {
		t.Fatal("KDBX 3.1 merge failed")
	}
	checkAttachment(t, db, find(db, "GitHub"), "id_ed25519.pub", "ssh-ed25519 AAAA attachment bytes")
}

// TestKeePassFile merges a file that KeePass wrote with itself.
func TestKeePassFile(t *testing.T) {
	path := "../third_party/gokeepasslib/tests/kdbx4/example.kdbx"
	creds := gkp.NewPasswordCredentials("abcdefg12345678")
	dir := t.TempDir()
	paths := app.Paths{Base: path, Local: path, Remote: path,
		Out: dir + "/merged.kdbx", Report: dir + "/report.json"}
	rep, err := mergeFiles(paths, creds, merge.Options{})
	must(t, err)
	if len(rep.Changes) != 0 || len(rep.Conflicts) != 0 {
		t.Fatalf("self merge has changes: %+v", rep)
	}
	_, err = kdbxfile.Open(paths.Out, creds)
	must(t, err)
}

func inHistory(entry *gkp.Entry, pass string) bool {
	for _, old := range entry.Histories {
		for i := range old.Entries {
			if old.Entries[i].GetPassword() == pass {
				return true
			}
		}
	}
	return false
}

func hasConflict(rep *merge.Report, kind merge.ConflictKind) bool {
	for _, conflict := range rep.Conflicts {
		if conflict.Kind == kind {
			return true
		}
	}
	return false
}

func checkValues(t *testing.T, entry *gkp.Entry, want map[string]string) {
	t.Helper()
	for key, value := range want {
		if got := entry.GetContent(key); got != value {
			t.Fatalf("field %s is %q, want %q", key, got, value)
		}
	}
}

func checkAttachment(t *testing.T, db *gkp.Database, entry *gkp.Entry, name, want string) {
	t.Helper()
	for _, ref := range entry.Binaries {
		if ref.Name != name {
			continue
		}
		data, err := db.FindBinary(ref.Value.ID).GetContentBytes()
		must(t, err)
		if string(data) != want {
			t.Fatalf("attachment %s has wrong content", name)
		}
		return
	}
	t.Fatalf("attachment %s is missing", name)
}

func hashes(t *testing.T, paths ...string) [32]byte {
	t.Helper()
	hasher := sha256.New()
	for _, path := range paths {
		data, err := os.ReadFile(path)
		must(t, err)
		hasher.Write(data)
	}
	var out [32]byte
	copy(out[:], hasher.Sum(nil))
	return out
}

func TestMergeDoesNotChangeInputsInMemory(t *testing.T) {
	env := newEnv(t, newBase(t))
	env.edit(env.travel, modifyPass("GitHub", "t1"))
	var dbs [3]*gkp.Database
	for i, path := range []string{env.base, env.home, env.travel} {
		db, err := kdbxfile.Open(path, creds())
		must(t, err)
		dbs[i] = db
	}
	res, err := merge.Merge(dbs[0], dbs[1], dbs[2], merge.Options{})
	must(t, err)
	must(t, kdbxfile.Save(res.Database, env.out))
	for i, db := range dbs {
		github := find(db, "GitHub")
		if github.GetContent("otp") == "" || github.Binaries[0].Value.ID != 0 {
			t.Fatalf("input %d changed", i)
		}
	}
	if find(dbs[1], "GitHub").GetPassword() != "gh-pass" {
		t.Fatal("local input changed")
	}
}

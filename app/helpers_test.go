// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package app_test

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/adapter/reportfile"
	"github.com/403-html/keerelay/app"
	"github.com/403-html/keerelay/core/merge"
)

const password = "correct horse battery staple"

var baseTime = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func creds() *gkp.DBCredentials { return gkp.NewPasswordCredentials(password) }

func wrapTime(moment time.Time) *wrappers.TimeWrapper { return &wrappers.TimeWrapper{Time: moment} }

func val(key, value string, protected bool) gkp.ValueData {
	return gkp.ValueData{Key: key, Value: gkp.V{Content: value, Protected: wrappers.NewBoolWrapper(protected)}}
}

func newEntry(title, user, pass string) gkp.Entry {
	entry := gkp.NewEntry()
	entry.Times = gkp.TimeData{
		CreationTime: wrapTime(baseTime), LastModificationTime: wrapTime(baseTime),
		LastAccessTime: wrapTime(baseTime), ExpiryTime: wrapTime(baseTime), LocationChanged: wrapTime(baseTime),
	}
	entry.Values = []gkp.ValueData{
		val("Title", title, false), val("UserName", user, false),
		val("Password", pass, true), val("URL", "https://"+title, false),
		val("Notes", "notes for "+title, false),
	}
	return entry
}

// newBase makes the base database. Version 4 is the default.
func newBase(t *testing.T, opts ...gkp.DatabaseOption) *gkp.Database {
	t.Helper()
	if len(opts) == 0 {
		opts = []gkp.DatabaseOption{gkp.WithDatabaseKDBXVersion40()}
	}
	db := gkp.NewDatabase(opts...)
	db.Credentials = creds()
	db.Content.Meta.DatabaseName = "Vault"
	db.Content.Meta.HistoryMaxItems = 10
	db.Content.Meta.CustomData = []gkp.CustomData{{Key: "plugin", Value: "1"}}
	db.Content.Meta.Unknown = []gkp.UnknownElement{{
		XMLName: xml.Name{Local: "FutureSetting"}, InnerXML: "keep me",
	}}
	root := &db.Content.Root.Groups[0]
	root.Name = "Root"
	root.Entries = nil
	youtube := newEntry("YouTube", "tim", "yt-pass")
	wiki := newEntry("Wikipedia", "tim", "wiki-pass")
	github := githubEntry(db)
	root.Entries = []gkp.Entry{youtube, wiki, github}
	work := gkp.NewGroup()
	work.Name = "Work"
	work.Entries = []gkp.Entry{newEntry("Jira", "tim", "jira-pass")}
	root.Groups = []gkp.Group{work}
	return db
}

// githubEntry has TOTP, an attachment, custom fields and history.
func githubEntry(db *gkp.Database) gkp.Entry {
	entry := newEntry("GitHub", "tim", "gh-pass")
	entry.Values = append(entry.Values,
		val("otp", "otpauth://totp/GitHub:tim?secret=JBSWY3DPEHPK3PXP", true),
		val("Recovery PIN", "1234", true))
	bin := db.AddBinary([]byte("ssh-ed25519 AAAA attachment bytes"))
	entry.Binaries = []gkp.BinaryReference{bin.CreateReference("id_ed25519.pub")}
	entry.CustomData = []gkp.CustomData{{Key: "KPXC_BROWSER", Value: "x"}}
	entry.Unknown = []gkp.UnknownElement{{
		XMLName: xml.Name{Local: "FutureField"}, InnerXML: "<A>1</A>",
	}}
	oldest := newEntry("GitHub", "tim", "old-pass-1")
	oldest.UUID = entry.UUID
	oldest.Times.LastModificationTime = wrapTime(baseTime.Add(-48 * time.Hour))
	older := newEntry("GitHub", "tim", "old-pass-2")
	older.UUID = entry.UUID
	older.Times.LastModificationTime = wrapTime(baseTime.Add(-24 * time.Hour))
	entry.Histories = []gkp.History{{Entries: []gkp.Entry{oldest, older}}}
	return entry
}

// testEnv is a test directory with base, home and travel databases.
type testEnv struct {
	t                  *testing.T
	dir                string
	base, home, travel string
	out, report        string
}

func newEnv(t *testing.T, base *gkp.Database) *testEnv {
	t.Helper()
	dir := t.TempDir()
	env := &testEnv{t: t, dir: dir,
		base: filepath.Join(dir, "base.kdbx"), home: filepath.Join(dir, "home.kdbx"),
		travel: filepath.Join(dir, "travel.kdbx"), out: filepath.Join(dir, "merged.kdbx"),
		report: filepath.Join(dir, "merge-report.json")}
	must(t, kdbxfile.Save(base, env.base))
	env.edit(env.home, nil)
	env.edit(env.travel, nil)
	return env
}

// edit writes path as a copy of base with fn applied.
func (env *testEnv) edit(path string, change func(db *gkp.Database)) {
	env.t.Helper()
	db, err := kdbxfile.Open(env.base, creds())
	must(env.t, err)
	if change != nil {
		change(db)
	}
	must(env.t, kdbxfile.Save(db, path))
}

func (env *testEnv) merge(opts merge.Options) (*merge.Report, *gkp.Database) {
	env.t.Helper()
	opts.Now = func() time.Time { return baseTime.Add(time.Hour) }
	rep, err := mergeFiles(app.Paths{
		Base: env.base, Local: env.home, Remote: env.travel, Out: env.out, Report: env.report,
	}, creds(), opts)
	must(env.t, err)
	db, err := kdbxfile.Open(env.out, creds())
	must(env.t, err)
	return rep, db
}

// mergeFiles runs the use case with the file adapters.
func mergeFiles(paths app.Paths, creds *gkp.DBCredentials, opts merge.Options) (*merge.Report, error) {
	service := app.Service{Vaults: kdbxfile.Store{Credentials: creds}, Reports: reportfile.Store{}}
	return service.MergeFiles(paths, opts)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// find returns the entry with the title, or nil.
func find(db *gkp.Database, title string) *gkp.Entry {
	var walk func(group *gkp.Group) *gkp.Entry
	walk = func(group *gkp.Group) *gkp.Entry {
		for i := range group.Entries {
			if group.Entries[i].GetTitle() == title {
				return &group.Entries[i]
			}
		}
		for i := range group.Groups {
			if entry := walk(&group.Groups[i]); entry != nil {
				return entry
			}
		}
		return nil
	}
	return walk(&db.Content.Root.Groups[0])
}

func findGroup(db *gkp.Database, name string) *gkp.Group {
	var walk func(group *gkp.Group) *gkp.Group
	walk = func(group *gkp.Group) *gkp.Group {
		if group.Name == name {
			return group
		}
		for i := range group.Groups {
			if found := walk(&group.Groups[i]); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(&db.Content.Root.Groups[0])
}

// modify sets a field like a KeePass client does: the old version
// goes into the history and the modification time changes.
func modify(db *gkp.Database, title, key, value string, when time.Time) {
	entry := find(db, title)
	old := *entry
	old.Histories = nil
	old.Values = append([]gkp.ValueData(nil), entry.Values...)
	if len(entry.Histories) == 0 {
		entry.Histories = []gkp.History{{}}
	}
	entry.Histories[0].Entries = append(entry.Histories[0].Entries, old)
	if i := entry.GetIndex(key); i >= 0 {
		entry.Values[i].Value.Content = value
	} else {
		entry.Values = append(entry.Values, val(key, value, false))
	}
	entry.Times.LastModificationTime = wrapTime(when)
}

// remove deletes an entry and adds a tombstone, like KeePass does.
func remove(db *gkp.Database, title string, when time.Time) {
	var walk func(group *gkp.Group) bool
	walk = func(group *gkp.Group) bool {
		for i := range group.Entries {
			if group.Entries[i].GetTitle() == title {
				id := group.Entries[i].UUID
				group.Entries = append(group.Entries[:i], group.Entries[i+1:]...)
				db.Content.Root.DeletedObjects = append(db.Content.Root.DeletedObjects,
					gkp.DeletedObjectData{UUID: id, DeletionTime: wrapTime(when)})
				return true
			}
		}
		for i := range group.Groups {
			if walk(&group.Groups[i]) {
				return true
			}
		}
		return false
	}
	walk(&db.Content.Root.Groups[0])
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return data
}

func hexUUID(entry *gkp.Entry) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 32)
	for _, part := range entry.UUID {
		out = append(out, digits[part>>4], digits[part&15])
	}
	return string(out)
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	gkp "github.com/tobischo/gokeepasslib/v3"
	"github.com/tobischo/gokeepasslib/v3/wrappers"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/fsstore"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/app/relay"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

const (
	password    = "correct horse"
	newPassword = "battery staple"
	fileMode    = 0o600
)

var errBroken = errors.New("broken")

type noEvents struct{}

func (noEvents) Publish(vault.Revision) {}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error %v, want %v", got, want)
	}
}

// register adds a device with a code, as a new device does.
func register(t *testing.T, server *relay.Service, name string) (vault.Device, string) {
	t.Helper()
	device, token, err := server.Pair(newCode(t, server), name, "test")
	must(t, err)
	return device, token
}

// newCode returns a code, as "keerelay-server code" does.
func newCode(t *testing.T, server *relay.Service) string {
	t.Helper()
	code, err := server.NewCode()
	must(t, err)
	return code.Text
}

func newServer(t *testing.T) *relay.Service {
	t.Helper()
	dir := t.TempDir()
	service, err := relay.New(relay.Config{},
		fsstore.Revisions{Dir: dir}, fsstore.Devices{Dir: dir}, noEvents{})
	must(t, err)
	return service
}

// remote is the vault as one device sees it. The hooks inject failures.
type remote struct {
	server *relay.Service
	device string
	calls  map[string]int
	// before runs before a call. after runs when the call is complete.
	before, after map[string]func() error
	corrupt       bool
	wrongUpload   bool
}

func (remote *remote) hook(hooks map[string]func() error, name string) error {
	if hook := hooks[name]; hook != nil {
		return hook()
	}
	return nil
}

func (remote *remote) call(name string, call func() error) error {
	remote.calls[name]++
	if err := remote.hook(remote.before, name); err != nil {
		return err
	}
	if err := call(); err != nil {
		return err
	}
	return remote.hook(remote.after, name)
}

func (remote *remote) Latest(context.Context) (rev vault.Revision, err error) {
	err = remote.call("latest", func() error { rev, err = remote.server.Latest(); return err })
	if err != nil {
		rev = vault.Revision{}
	}
	return rev, err
}

func (remote *remote) Revisions(context.Context) (revs []vault.Revision, err error) {
	err = remote.call("revisions", func() error { revs = remote.server.Revisions(); return nil })
	return revs, err
}

func (remote *remote) Download(_ context.Context, number uint64) (data []byte, err error) {
	err = remote.call("download", func() error { _, data, err = remote.server.Download(number); return err })
	if remote.corrupt {
		data = append([]byte("x"), data...)
	}
	return data, err
}

func (remote *remote) Upload(_ context.Context, upload vault.Upload) (rev vault.Revision, err error) {
	upload.Device = remote.device
	err = remote.call("upload", func() error { rev, err = remote.server.Upload(upload); return err })
	if remote.wrongUpload {
		rev.SHA256 = vault.Sum(nil)
	}
	return rev, err
}

func (remote *remote) Restore(_ context.Context, number uint64, pre vault.Preconditions) (rev vault.Revision, err error) {
	err = remote.call("restore", func() error { rev, err = remote.server.Restore(remote.device, number, pre); return err })
	return rev, err
}

func (remote *remote) Acknowledge(_ context.Context, number uint64) error {
	return remote.call("acknowledge", func() error { return remote.server.SetBase(remote.device, number) })
}

// device is one device with real adapters in a temporary directory.
type device struct {
	t         *testing.T
	service   client.Service
	remote    *remote
	store     devicestore.Store
	dir, path string
	delays    []time.Duration
	// asked has the labels of the password questions.
	asked    []string
	password string
	// unlocked means that a daemon has the password.
	unlocked bool
	// locked means that a daemon has no password and cannot ask for it.
	locked bool
	offset time.Duration
}

func newDevice(t *testing.T, server *relay.Service, name string) *device {
	t.Helper()
	registered, _ := register(t, server, name)
	dir := t.TempDir()
	dev := &device{
		t: t, dir: dir, path: filepath.Join(dir, name+".kdbx"), password: password,
		remote: &remote{
			server: server, device: registered.DeviceID, calls: map[string]int{},
			before: map[string]func() error{}, after: map[string]func() error{},
		},
		store: devicestore.Store{Dir: filepath.Join(dir, "state")},
	}
	dev.restart()
	return dev
}

// restart makes new adapters, like a new process.
func (dev *device) restart() {
	dev.asked = nil
	dev.service = client.Service{
		Database: dev.path, Server: "https://one", DeviceID: dev.remote.device,
		Remote: dev.remote, States: dev.store,
		Files:     dbfile.Store{Backups: filepath.Join(dev.dir, "backups")},
		Databases: &kdbxfile.Unlocker{Ask: dev.ask, Ready: func() bool { return dev.unlocked }},
		Now:       func() time.Time { return time.Now().Add(dev.offset) },
		Pause: func(ctx context.Context, delay time.Duration) error {
			dev.delays = append(dev.delays, delay)
			return ctx.Err()
		},
	}
}

func (dev *device) ask(label string, attempt int) ([]*gkp.DBCredentials, error) {
	if dev.locked {
		return nil, replica.ErrLocked
	}
	if attempt > 0 {
		return nil, replica.ErrCredentials
	}
	dev.asked = append(dev.asked, label)
	return []*gkp.DBCredentials{gkp.NewPasswordCredentials(dev.password)}, nil
}

func (dev *device) setup() client.Result {
	dev.t.Helper()
	result, err := dev.service.Setup(context.Background(), client.Options{})
	must(dev.t, err)
	return result
}

func (dev *device) setupErr(want error) {
	dev.t.Helper()
	_, err := dev.service.Setup(context.Background(), client.Options{})
	wantErr(dev.t, err, want)
}

func (dev *device) sync() client.Result {
	dev.t.Helper()
	result, err := dev.service.Sync(context.Background(), client.Options{})
	must(dev.t, err)
	return result
}

func (dev *device) syncErr(want error) client.Result {
	dev.t.Helper()
	result, err := dev.service.Sync(context.Background(), client.Options{})
	wantErr(dev.t, err, want)
	return result
}

func (dev *device) state() replica.State {
	dev.t.Helper()
	state, err := dev.store.Load()
	must(dev.t, err)
	return state
}

func (dev *device) bytes() []byte {
	dev.t.Helper()
	data, err := os.ReadFile(dev.path)
	must(dev.t, err)
	return data
}

func (dev *device) write(data []byte) {
	dev.t.Helper()
	must(dev.t, os.WriteFile(dev.path, data, fileMode))
}

func (dev *device) open() *gkp.Database {
	dev.t.Helper()
	db, err := kdbxfile.Open(dev.path, gkp.NewPasswordCredentials(dev.password))
	must(dev.t, err)
	return db
}

// edit changes the local database like a password manager does.
func (dev *device) edit(change func(root *gkp.Group)) {
	dev.t.Helper()
	db := dev.open()
	change(&db.Content.Root.Groups[0])
	must(dev.t, kdbxfile.Save(db, dev.path))
}

// deleteGroups deletes all subgroups with deletion records, like an app.
func (dev *device) deleteGroups() {
	dev.t.Helper()
	db := dev.open()
	root := &db.Content.Root.Groups[0]
	for _, group := range root.Groups {
		db.Content.Root.DeletedObjects = append(db.Content.Root.DeletedObjects,
			gkp.DeletedObjectData{UUID: group.UUID, DeletionTime: &wrappers.TimeWrapper{Time: time.Now()}})
	}
	root.Groups = nil
	must(dev.t, kdbxfile.Save(db, dev.path))
}

func (dev *device) field(title, key string) string {
	dev.t.Helper()
	root := dev.open().Content.Root.Groups[0]
	for i := range root.Entries {
		if root.Entries[i].GetTitle() == title {
			return root.Entries[i].GetContent(key)
		}
	}
	return ""
}

func (dev *device) resolveAll(choice merge.Choice) {
	dev.t.Helper()
	_, err := dev.service.Conflicts()
	must(dev.t, err)
	choices := map[string]merge.Choice{}
	for _, key := range dev.state().Conflict.Open() {
		choices[key] = choice
	}
	_, err = dev.service.Resolve(choices)
	must(dev.t, err)
}

func newEntry(title, secret string) gkp.Entry {
	entry := gkp.NewEntry()
	entry.Values = []gkp.ValueData{
		{Key: "Title", Value: gkp.V{Content: title}},
		{Key: "UserName", Value: gkp.V{Content: "user"}},
		{Key: "Password", Value: gkp.V{Content: secret, Protected: wrappers.NewBoolWrapper(true)}},
	}
	return entry
}

func set(title, key, value string) func(*gkp.Group) {
	return func(root *gkp.Group) {
		for i := range root.Entries {
			entry := &root.Entries[i]
			if entry.GetTitle() == title {
				entry.Values[entry.GetIndex(key)].Value.Content = value
				entry.Times.LastModificationTime = &wrappers.TimeWrapper{Time: time.Now()}
			}
		}
	}
}

func add(title string) func(*gkp.Group) {
	return func(root *gkp.Group) { root.Entries = append(root.Entries, newEntry(title, title+"-pass")) }
}

func remove(title string) func(*gkp.Group) {
	return func(root *gkp.Group) {
		for i := range root.Entries {
			if root.Entries[i].GetTitle() == title {
				root.Entries = append(root.Entries[:i], root.Entries[i+1:]...)
				return
			}
		}
	}
}

// create writes the first local database.
func (dev *device) create() {
	dev.t.Helper()
	db := gkp.NewDatabase(gkp.WithDatabaseKDBXVersion40())
	db.Credentials = gkp.NewPasswordCredentials(password)
	root := &db.Content.Root.Groups[0]
	root.Entries = []gkp.Entry{newEntry("wiki", "wiki-pass"), newEntry("mail", "mail-pass")}
	must(dev.t, kdbxfile.Save(db, dev.path))
}

// pair returns two devices that are in sync at revision 1.
func pair(t *testing.T) (*device, *device) {
	t.Helper()
	server := newServer(t)
	home, travel := newDevice(t, server, "home"), newDevice(t, server, "travel")
	home.create()
	home.setup()
	travel.setup()
	return home, travel
}

// diverge makes the same entry different on both devices. Travel
// publishes its version first.
func diverge(t *testing.T) (*device, *device) {
	t.Helper()
	home, travel := pair(t)
	travel.edit(set("wiki", "Password", "travel-pass"))
	travel.sync()
	home.edit(set("wiki", "Password", "home-pass"))
	return home, travel
}

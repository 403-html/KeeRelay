// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/tray"
)

// scanDelay is the time between two looks for new copies, for example
// from "keerelay -copy usb init".
const scanDelay = 30 * time.Second

// Home is the port for the main daemon. It also manages the other copies.
type Home interface {
	Daemon
	// Copies returns the names of the other copies. With a name, it
	// first makes that copy and starts its daemon.
	Copies(ctx context.Context, add string) ([]string, error)
	// RemoveCopy stops the daemon of a copy and deletes its settings.
	RemoveCopy(ctx context.Context, name string) error
}

// GroupConfig has the ports of the tray client. Config.Daemon is not used.
type GroupConfig struct {
	Config
	Home Home
	// Open returns the daemon of another copy.
	Open func(name string) Daemon
}

// Group shows all copies in one icon. Each copy has its own Service, and
// the menu acts on the selected copy.
type Group struct {
	config GroupConfig
	dialog sync.Mutex

	// The lock protects the fields below.
	lock     sync.Mutex
	ctx      context.Context
	children []*child
	selected *child
}

// child is one copy. name is empty for the main settings.
type child struct {
	name    string
	service *Service
	menu    tray.Menu
	stop    func()
}

// NewGroup returns the tray client for all copies.
func NewGroup(config GroupConfig) *Group {
	group := &Group{config: config, ctx: context.Background()}
	group.selected = group.add("", config.Home)
	return group
}

// add needs the lock, or must run before Run.
func (group *Group) add(name string, daemon Daemon) *child {
	added := &child{name: name, menu: tray.View{Copy: name != ""}.Menu(group.config.Now()), stop: func() {}}
	config := group.config.Config
	config.Daemon, config.Screen = daemon, childScreen{group, added}
	config.Welcome = config.Welcome && name == ""
	config.Desktop = notifier{Desktop: config.Desktop, group: group, child: added}
	added.service = New(config)
	added.service.dialog = &group.dialog
	added.service.view.Copy = name != ""
	group.children = append(group.children, added)
	return added
}

// Run shows all copies until the context ends.
func (group *Group) Run(ctx context.Context) {
	group.lock.Lock()
	group.ctx = ctx
	main := group.children[0]
	group.lock.Unlock()
	go main.service.Run(ctx)
	for ctx.Err() == nil {
		if names, err := group.config.Home.Copies(ctx, ""); err == nil {
			group.refresh(names)
		}
		pause(ctx, scanDelay)
	}
}

// refresh starts a Service for each new copy and stops it for each
// removed copy.
func (group *Group) refresh(names []string) {
	group.lock.Lock()
	defer group.lock.Unlock()
	kept := group.children[:1]
	for _, existing := range group.children[1:] {
		if slices.Contains(names, existing.name) {
			kept = append(kept, existing)
			continue
		}
		existing.stop()
		if group.selected == existing {
			group.selected = group.children[0]
		}
	}
	group.children = kept
	for _, name := range names {
		if group.find(name) == nil && len(group.children) < replica.MaxCopies {
			added := group.add(name, group.config.Open(name))
			ctx, stop := context.WithCancel(group.ctx)
			added.stop = stop
			go added.service.Run(ctx)
		}
	}
	group.show()
}

// find needs the lock.
func (group *Group) find(name string) *child {
	for _, existing := range group.children {
		if existing.name == name {
			return existing
		}
	}
	return nil
}

// show needs the lock. It never calls a Service, because a Service holds
// its own lock when it shows its menu.
func (group *Group) show() {
	menus, names := make([]tray.Menu, len(group.children)), make([]string, len(group.children))
	for i, existing := range group.children {
		menus[i], names[i] = existing.menu, group.label(existing)
	}
	shown := tray.Shown(menus)
	selected := slices.Index(group.children, group.selected)
	if !slices.Contains(shown, selected) {
		selected = shown[0]
		group.selected = group.children[selected]
	}
	group.config.Screen.Show(tray.Combine(names, menus, selected))
}

// label needs the lock. The main settings have the name of the folder of
// their database.
func (group *Group) label(existing *child) string {
	if existing.name != "" {
		return existing.name
	}
	var taken []string
	for _, other := range group.children[1:] {
		taken = append(taken, other.name)
	}
	if existing.menu.Database == "" {
		return "main"
	}
	return replica.CopyName(existing.menu.Database, taken)
}

// Click does the action of a menu item for the selected copy.
func (group *Group) Click(ctx context.Context, action tray.Action) {
	if index, ok := tray.CopyIndex(action); ok {
		group.lock.Lock()
		if index < len(group.children) {
			group.selected = group.children[index]
		}
		group.show()
		group.lock.Unlock()
		return
	}
	group.lock.Lock()
	selected := group.selected
	group.lock.Unlock()
	switch action {
	case tray.AddCopy:
		group.withDialogs(ctx, action, selected.service, group.addCopy)
	case tray.RemoveCopy:
		group.withDialogs(ctx, action, selected.service, func(ctx context.Context) error {
			return group.removeCopy(ctx, selected)
		})
	default:
		selected.service.Click(ctx, action)
	}
}

func (group *Group) withDialogs(ctx context.Context, action tray.Action, service *Service, run func(context.Context) error) {
	if !group.dialog.TryLock() {
		return
	}
	defer group.dialog.Unlock()
	ctx, end := group.config.Dialogs.Begin(ctx)
	defer end()
	service.report(ctx, action, run(ctx))
}

// addCopy asks for a database and a code, and makes a copy for them.
func (group *Group) addCopy(ctx context.Context) error {
	group.lock.Lock()
	main, taken := group.children[0].service, []string{}
	for _, existing := range group.children {
		taken = append(taken, group.label(existing))
	}
	group.lock.Unlock()
	database, _, err := main.selectDatabase(ctx, "")
	if err != nil {
		return err
	}
	health, err := group.config.Home.Health(ctx)
	if err != nil {
		return err
	}
	name := replica.CopyName(database, taken)
	names, err := group.config.Home.Copies(ctx, name)
	if err != nil {
		return err
	}
	group.refresh(names)
	group.lock.Lock()
	added := group.find(name)
	if added != nil {
		group.selected = added
		group.show()
	}
	group.lock.Unlock()
	if added == nil {
		return errNoCopy
	}
	return added.service.connectTo(ctx, health.Server, database)
}

// removeCopy revokes a copy and forgets it. The database file stays.
func (group *Group) removeCopy(ctx context.Context, removed *child) error {
	group.lock.Lock()
	label := group.label(removed)
	group.lock.Unlock()
	if _, err := group.config.Dialogs.Ask(ctx, tray.Question{
		Title: "Remove the copy", Text: tray.RemoveText(label), First: "Remove", Cancel: "Cancel", Danger: true,
	}); err != nil {
		return err
	}
	warning, err := removed.service.config.Daemon.Leave(ctx)
	if err != nil {
		return err
	}
	if removed.name != "" {
		if err := group.config.Home.RemoveCopy(ctx, removed.name); err != nil {
			return err
		}
		names, err := group.config.Home.Copies(ctx, "")
		if err != nil {
			return err
		}
		group.refresh(names)
	}
	if warning == "" {
		return nil
	}
	return group.config.Dialogs.Show(ctx, "Remove the copy", warning)
}

// childScreen gets the menu of one copy.
type childScreen struct {
	group *Group
	child *child
}

func (screen childScreen) Show(menu tray.Menu) {
	screen.group.lock.Lock()
	defer screen.group.lock.Unlock()
	screen.child.menu = menu
	if slices.Contains(screen.group.children, screen.child) {
		screen.group.show()
	}
}

// notifier puts the name of the copy before a notification if the menu
// shows more than one copy.
type notifier struct {
	Desktop
	group *Group
	child *child
}

func (notifier notifier) Notify(text string) error {
	notifier.group.lock.Lock()
	menus := make([]tray.Menu, len(notifier.group.children))
	for i, existing := range notifier.group.children {
		menus[i] = existing.menu
	}
	if len(tray.Shown(menus)) > 1 {
		text = notifier.group.label(notifier.child) + ": " + text
	}
	notifier.group.lock.Unlock()
	return notifier.Desktop.Notify(text)
}

// errNoCopy means that the tray client has no place for a new copy.
var errNoCopy = errors.New("the tray client shows no more copies")

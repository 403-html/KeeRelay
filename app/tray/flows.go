// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package tray

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

// name is the title of the dialogs.
const name = "KeeRelay"

// flow is what one menu item does. A flow with dialogs does not start
// while the dialogs of another flow are open.
type flow struct {
	run     func(service *Service, ctx context.Context) error
	dialogs bool
}

var flows = map[tray.Action]flow{
	tray.Fix:         {(*Service).fix, true},
	tray.Sync:        {func(service *Service, ctx context.Context) error { return service.config.Daemon.Sync(ctx) }, false},
	tray.Pause:       {(*Service).togglePause, false},
	tray.Open:        {(*Service).open, false},
	tray.History:     {(*Service).history, true},
	tray.Devices:     {(*Service).devices, true},
	tray.Server:      {(*Service).connect, true},
	tray.ConfigFile:  {(*Service).openConfig, false},
	tray.Lock:        {(*Service).forget, false},
	tray.DaemonLogin: {(*Service).toggleDaemonLogin, false},
	tray.TrayLogin:   {(*Service).toggleTrayLogin, false},
	tray.Diagnostics: {(*Service).diagnostics, true},
	tray.Quit:        {func(service *Service, _ context.Context) error { service.config.Quit(); return nil }, false},
}

// Click does the action of a menu item. It returns when the action is
// complete, so call it in its own goroutine.
func (service *Service) Click(ctx context.Context, action tray.Action) {
	flow := flows[action]
	if flow.dialogs {
		if !service.dialog.TryLock() {
			return
		}
		defer service.dialog.Unlock()
	}
	err := flow.run(service, ctx)
	if err == nil || errors.Is(err, tray.ErrCancelled) || ctx.Err() != nil {
		return
	}
	if failed := service.config.Dialogs.Fail(ctx, err.Error()); failed != nil {
		service.config.Log(string(action), errors.Join(err, failed))
	}
}

// fix does what the status needs.
func (service *Service) fix(ctx context.Context) error {
	switch service.current().Remedy() {
	case tray.Start:
		defer service.refreshLogins()
		return service.config.Desktop.Start(ctx)
	case tray.Review:
		return service.review(ctx)
	case tray.Unlock:
		if err := service.unlock(ctx); err != nil {
			return err
		}
		return service.resumeWork(ctx)
	case tray.Connect:
		return service.connect(ctx)
	case tray.Accept:
		return service.accept(ctx)
	}
	return nil
}

// resumeWork completes the sync of the user. Without a pause, the daemon
// does this itself.
func (service *Service) resumeWork(ctx context.Context) error {
	if !service.current().Report.Paused {
		return nil
	}
	return service.config.Daemon.Sync(ctx)
}

func (service *Service) togglePause(ctx context.Context) error {
	return service.config.Daemon.Pause(ctx, !service.current().Report.Paused)
}

func (service *Service) open(ctx context.Context) error {
	// The settings can have a new path.
	service.refreshHealth(ctx)
	return service.config.Desktop.Open(service.current().Database)
}

func (service *Service) openConfig(ctx context.Context) error {
	health, err := service.config.Daemon.Health(ctx)
	if err != nil {
		return err
	}
	return service.config.Desktop.Open(health.ConfigFile)
}

func (service *Service) toggleDaemonLogin(ctx context.Context) error {
	defer service.refreshLogins()
	return service.config.Desktop.SetDaemonLogin(ctx, !service.current().DaemonLogin)
}

func (service *Service) toggleTrayLogin(context.Context) error {
	defer service.refreshLogins()
	return service.config.Desktop.SetTrayLogin(!service.current().TrayLogin)
}

func (service *Service) diagnostics(ctx context.Context) error {
	var known *status.Health
	if health, err := service.config.Daemon.Health(ctx); err == nil {
		known = &health
	}
	text := service.current().DiagnosticsText(known, service.config.Now())
	return service.config.Dialogs.Show(ctx, name+" diagnostics", text)
}

// unlock asks for the password until it is right or the user stops.
func (service *Service) unlock(ctx context.Context) error {
	text := "Master password of the database.\nThe daemon keeps it in memory until you remove it there."
	for {
		password, err := service.config.Dialogs.Secret(ctx, name, text)
		if err != nil {
			return err
		}
		err = service.config.Daemon.Unlock(ctx, password)
		if !errors.Is(err, replica.ErrCredentials) {
			return err
		}
		text = "The password or the key file is wrong. Try again."
	}
}

// unlocked calls again after an unlock, if the daemon needs a password.
func (service *Service) unlocked(ctx context.Context, call func() error) error {
	err := call()
	if !errors.Is(err, replica.ErrLocked) && !errors.Is(err, replica.ErrCredentials) {
		return err
	}
	if err := service.unlock(ctx); err != nil {
		return err
	}
	return call()
}

// review shows each conflict and stores each choice at once. So the user
// can stop and continue later.
func (service *Service) review(ctx context.Context) error {
	var items []merge.Comparison
	err := service.unlocked(ctx, func() (err error) {
		items, err = service.config.Daemon.Conflicts(ctx)
		return err
	})
	if err != nil {
		return err
	}
	for i, item := range items {
		local, err := service.config.Dialogs.Ask(ctx, tray.Question{
			Title: fmt.Sprintf("Conflict %d of %d", i+1, len(items)), Private: true,
			Text:  tray.ConflictText(item, service.config.Now().Location()),
			First: "Keep this device", Second: "Keep the server", Cancel: "Later",
		})
		if err != nil {
			return err
		}
		choice := merge.ChoiceRemote
		if local {
			choice = merge.ChoiceLocal
		}
		if err := service.config.Daemon.Resolve(ctx, replica.KeyOf(item.Conflict), choice); err != nil {
			return err
		}
	}
	return service.resumeWork(ctx)
}

func (service *Service) history(ctx context.Context) error {
	revs, err := service.config.Daemon.Revisions(ctx)
	if err != nil {
		return err
	}
	rows := tray.RevisionRows(revs, service.config.Now().Location())
	if len(rows) == 0 {
		return service.config.Dialogs.Show(ctx, name+" history", "There is no older revision on the server.\n")
	}
	index, err := service.config.Dialogs.Pick(ctx, tray.List{
		Title: name + " history", Text: "Older revisions on the server", Rows: texts(rows), Button: "Restore…",
	})
	if err != nil {
		return err
	}
	selected := rows[index].Key
	if _, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: name, First: "Restore", Cancel: "Cancel",
		Text: fmt.Sprintf("Restore revision %d?\n\nKeeRelay first syncs your changes. Then it makes a new revision "+
			"with the old data. No revision is deleted.\n\nYour other devices ask before they use the old data.", selected.Number),
	}); err != nil {
		return err
	}
	return service.restore(ctx, selected)
}

func (service *Service) restore(ctx context.Context, rev vault.Revision) error {
	err := service.unlocked(ctx, func() error { return service.config.Daemon.Restore(ctx, rev.Number, rev.SHA256) })
	if err == nil {
		service.notify(status.NoticeRestored)
	}
	return err
}

// accept takes a revision with old data that another device restored.
func (service *Service) accept(ctx context.Context) error {
	revs, err := service.config.Daemon.Revisions(ctx)
	if err != nil {
		return err
	}
	latest, ok := vault.Latest(revs)
	if !ok {
		return vault.ErrNotFound
	}
	if _, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: name, First: "Accept", Cancel: "Cancel",
		Text: fmt.Sprintf("Revision %d on the server has old data.\n\nAccept it only if you restored an old revision "+
			"on another device. If you did not, somebody possibly changed the server.", latest.Number),
	}); err != nil {
		return err
	}
	return service.restore(ctx, latest)
}

func (service *Service) devices(ctx context.Context) error {
	health, err := service.config.Daemon.Health(ctx)
	if err != nil {
		return err
	}
	token, err := service.adminToken(ctx, health.Server)
	if err != nil {
		return err
	}
	devices, err := service.listDevices(ctx, health.Server, token)
	if err != nil {
		// The admin possibly changed the token.
		service.setAdmin(tray.Connection{})
		return err
	}
	rows := tray.DeviceRows(devices, health.DeviceID, service.config.Now().Location())
	if len(rows) == 0 {
		return service.config.Dialogs.Show(ctx, name+" devices", "There are no active devices.\n")
	}
	index, err := service.config.Dialogs.Pick(ctx, tray.List{
		Title: name + " devices", Text: "Devices with access to the server", Rows: texts(rows), Button: "Revoke…",
	})
	if err != nil {
		return err
	}
	device := rows[index].Key
	if _, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: name, First: "Revoke", Cancel: "Cancel",
		Text: fmt.Sprintf("Revoke %q (%s)?\n\nThe device cannot sync any more. It keeps its copy of the database. "+
			"You cannot undo this.", device.Name, device.DeviceID),
	}); err != nil {
		return err
	}
	return service.config.Daemon.Revoke(ctx, health.Server, token, device.DeviceID)
}

func texts[key any](rows []tray.Row[key]) []string {
	var list []string
	for _, row := range rows {
		list = append(list, row.Text)
	}
	return list
}

// connect changes the server, or sets up this device. One form has the
// address and the token. It comes again if the server needs another token.
func (service *Service) connect(ctx context.Context) error {
	health, err := service.config.Daemon.Health(ctx)
	if err != nil {
		return err
	}
	server, database, hint := health.Server, "", ""
	for {
		form, err := service.config.Dialogs.Connect(ctx, name+" server", connectText(server, hint))
		if err != nil {
			return err
		}
		server = cmp.Or(strings.TrimRight(strings.TrimSpace(form.Server), "/"), server)
		if health.Database == "" && database == "" {
			if database, err = service.selectDatabase(ctx); err != nil {
				return err
			}
		}
		err = service.link(ctx, server, database, strings.TrimSpace(form.Token))
		switch {
		case errors.Is(err, replica.ErrNoToken):
			hint = "The server needs a token for this device."
		case errors.Is(err, vault.ErrUnauthorized):
			hint = "The server does not accept this token."
		default:
			return err
		}
	}
}

func connectText(server, hint string) string {
	text := "Server address, for example https://keerelay.example:8443"
	if server != "" {
		text = "Current server: " + server + "\nAn empty address keeps this server."
	}
	text += "\n\nUse the admin token or a device token. A connected device needs the admin token only for its devices list."
	if hint != "" {
		return hint + "\n\n" + text
	}
	return text
}

// link connects the device. It sends the token only if it is necessary,
// and then finds out if it is the admin token.
func (service *Service) link(ctx context.Context, server, database, token string) error {
	connect := func(token string) error {
		return service.unlocked(ctx, func() error { return service.config.Daemon.Connect(ctx, server, database, token) })
	}
	err := connect("")
	enroll := errors.Is(err, replica.ErrNoToken) && token != ""
	if enroll {
		err = connect(token)
	}
	if err != nil {
		return err
	}
	service.refreshHealth(ctx)
	if token == "" {
		return nil
	}
	_, err = service.listDevices(ctx, server, token)
	if enroll && errors.Is(err, vault.ErrUnauthorized) {
		// This is a device token, and the device is now connected.
		return nil
	}
	return err
}

// listDevices keeps the token in memory if it is the admin token.
func (service *Service) listDevices(ctx context.Context, server, token string) ([]vault.Device, error) {
	devices, err := service.config.Daemon.Devices(ctx, server, token)
	if err == nil {
		service.setAdmin(tray.Connection{Server: server, Token: token})
	}
	return devices, err
}

func (service *Service) setAdmin(admin tray.Connection) {
	service.lock.Lock()
	defer service.lock.Unlock()
	service.admin = admin
}

// adminToken returns the token for this server only. It asks if there is
// none.
func (service *Service) adminToken(ctx context.Context, server string) (string, error) {
	service.lock.Lock()
	admin := service.admin
	service.lock.Unlock()
	if admin.Token != "" && admin.Server == server {
		return admin.Token, nil
	}
	return service.config.Dialogs.Secret(ctx, name+" devices",
		"Admin token of "+server+".\nKeeRelay keeps it in memory until you quit.")
}

// forget removes the admin token here and the password in the daemon.
func (service *Service) forget(ctx context.Context) error {
	service.setAdmin(tray.Connection{})
	return service.config.Daemon.Lock(ctx)
}

func (service *Service) selectDatabase(ctx context.Context) (string, error) {
	exists, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: name, Text: "Is there a copy of the database on this device?",
		First: "Select the file", Second: "Download it", Cancel: "Cancel",
	})
	if err != nil {
		return "", err
	}
	return service.config.Dialogs.File(ctx, "KeePass database", !exists)
}

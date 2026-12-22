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
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/tray"
	"github.com/403-html/keerelay/core/vault"
)

// flow is what one menu item does. A flow with dialogs does not start
// while the dialogs of another flow are open.
type flow struct {
	run     func(service *Service, ctx context.Context) error
	dialogs bool
}

var flows = map[tray.Action]flow{
	tray.Fix:         {(*Service).fix, true},
	tray.Sync:        {(*Service).syncNow, false},
	tray.Pause:       {(*Service).togglePause, false},
	tray.Open:        {(*Service).open, false},
	tray.History:     {(*Service).history, true},
	tray.Server:      {(*Service).connect, true},
	tray.ConfigFile:  {(*Service).openConfig, false},
	tray.Lock:        {func(service *Service, ctx context.Context) error { return service.config.Daemon.Lock(ctx) }, false},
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
		// The error is also in the window of the task.
		var end func()
		ctx, end = service.config.Dialogs.Begin(ctx)
		defer end()
	}
	service.report(ctx, action, flow.run(service, ctx))
}

// report shows the error of an action.
func (service *Service) report(ctx context.Context, action tray.Action, err error) {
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

// syncNow shows the sync at once. The daemon reports it only when the
// sync starts.
func (service *Service) syncNow(ctx context.Context) error {
	service.update(func(view *tray.View) { view.Starting = true })
	err := service.config.Daemon.Sync(ctx)
	service.lock.Lock()
	service.sent = err == nil
	service.lock.Unlock()
	if err != nil {
		service.update(func(view *tray.View) { view.Starting = false })
	}
	return err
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
	// The number is only for a device that the server accepts.
	var others *int
	if count, err := service.config.Daemon.Others(ctx); err == nil {
		others = &count
	}
	facts := service.current().Facts(known, others, service.config.Now())
	return service.config.Dialogs.Facts(ctx, "Diagnostics", facts)
}

// unlock asks for the password until it is right or the user stops.
func (service *Service) unlock(ctx context.Context) error {
	prompt := tray.Prompt{
		Title: "Unlock", Button: "Unlock",
		Text: "Type the master password of the database. The daemon keeps it in memory until you forget it.",
	}
	for {
		password, err := service.config.Dialogs.Secret(ctx, prompt)
		if err != nil {
			return err
		}
		err = service.config.Daemon.Unlock(ctx, password)
		if !errors.Is(err, replica.ErrCredentials) {
			return err
		}
		prompt.Problem = "The password or the key file is wrong. Try again."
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
		conflict := tray.ConflictView(item, service.config.Now().Location())
		conflict.Title = fmt.Sprintf("Conflict %d of %d", i+1, len(items))
		local, err := service.config.Dialogs.Choose(ctx, conflict)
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
		return service.config.Dialogs.Show(ctx, "History", "There is no older revision on the server.")
	}
	index, err := service.config.Dialogs.Pick(ctx, tray.List{
		Title: "History", Text: "Select an older revision on the server to restore it.", Rows: lines(rows), Button: "Restore…",
	})
	if err != nil {
		return err
	}
	selected := rows[index].Key
	if _, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: "Restore", First: "Restore", Cancel: "Cancel",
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
		Title: "Restored revision", First: "Accept", Cancel: "Cancel",
		Text: fmt.Sprintf("Revision %d on the server has old data.\n\nAccept it only if you restored an old revision "+
			"on another device. If you did not, somebody possibly changed the server.", latest.Number),
	}); err != nil {
		return err
	}
	return service.restore(ctx, latest)
}

func lines[key any](rows []tray.Row[key]) []tray.Line {
	var list []tray.Line
	for _, row := range rows {
		list = append(list, row.Line)
	}
	return list
}

// connect changes the server, or sets up this device.
func (service *Service) connect(ctx context.Context) error {
	return service.connectTo(ctx, "", "")
}

// connectTo asks for a server and a code, and then for the database if
// there is none. server and database are for a new copy, or empty.
func (service *Service) connectTo(ctx context.Context, server, database string) error {
	health, err := service.config.Daemon.Health(ctx)
	if err != nil {
		return err
	}
	added := database != ""
	first := !added && service.isNew(health)
	server, err = service.reach(ctx, cmp.Or(health.Server, server), database)
	problem := ""
	if first || added {
		problem = tray.FileProblem(err, false)
	}
	if problem != "" || (err == nil && first && health.Database == "") {
		err = service.place(ctx, server, problem)
	}
	if err != nil {
		return err
	}
	return service.finish(ctx, server, first)
}

// started tells welcome about the first report after the start.
func (service *Service) started(report status.Report) {
	if report.State == status.Pending || report.State == status.Synchronizing {
		return
	}
	select {
	case service.ready <- report.Cause == status.CauseSetup:
	default:
	}
}

// welcome opens windows after the user started the program. Without them,
// a desktop without tray icons shows nothing.
func (service *Service) welcome(ctx context.Context) {
	if !service.config.Desktop.ShowsTray() {
		service.warnNoTray(ctx)
	}
	select {
	case <-ctx.Done():
	case setup := <-service.ready:
		if setup {
			service.Click(ctx, tray.Fix)
		}
	}
}

func (service *Service) warnNoTray(ctx context.Context) {
	service.dialog.Lock()
	defer service.dialog.Unlock()
	ctx, end := service.config.Dialogs.Begin(ctx)
	defer end()
	service.report(ctx, tray.Diagnostics, service.config.Dialogs.Show(ctx, "No tray icon", tray.NoTrayText))
}

// isNew reports if the device has no linked database. An older version
// could save the path of a database that has no link.
func (service *Service) isNew(health status.Health) bool {
	return health.Database == "" || service.current().Report.Cause == status.CauseSetup
}

// reach connects to the server that the user types, and returns it. One
// form has the address and the code. It comes again after a wrong code.
func (service *Service) reach(ctx context.Context, server, database string) (string, error) {
	hint := ""
	for {
		form, err := service.config.Dialogs.Connect(ctx, tray.Prompt{
			Title: "Server", Text: connectText(server), Problem: hint, Button: "Connect",
		})
		if err != nil {
			return server, err
		}
		typed := readForm(form, server)
		server = typed.Server
		err = service.link(ctx, setup.Link{Server: server, Database: database, Code: typed.Code, Hash: typed.Hash})
		switch {
		case errors.Is(err, replica.ErrNoToken):
			hint = "The server needs a code for this device."
		case errors.Is(err, vault.ErrNotACode):
			hint = "This is not a code. A code has 6 digits, for example 123-456."
		case errors.Is(err, vault.ErrUnauthorized):
			hint = "The server does not accept this code. A code works one time, for 20 minutes."
		default:
			return server, err
		}
	}
}

// place links a database until it is one that the server accepts.
func (service *Service) place(ctx context.Context, server, problem string) error {
	for {
		database, created, err := service.selectDatabase(ctx, problem)
		if err != nil {
			return err
		}
		err = service.link(ctx, setup.Link{Server: server, Database: database})
		if problem = tray.FileProblem(err, !created); problem == "" {
			return err
		}
	}
}

// finish tells that the device is connected. After the first setup, it
// also offers the start at login, because only the icon notifies the user.
func (service *Service) finish(ctx context.Context, server string, first bool) error {
	done := "This device is connected to " + server + "."
	daemon, icon, supported := service.config.Desktop.Logins()
	if !first || (icon && (daemon || !supported)) {
		return service.config.Dialogs.Show(ctx, "Connected", done)
	}
	if _, err := service.config.Dialogs.Ask(ctx, tray.Question{
		Title: "Connected", First: "Start at login", Cancel: "Not now",
		Text: done + "\n\nStart KeeRelay at each login? Without its icon, you get no notification about a conflict or a problem.",
	}); err != nil {
		return err
	}
	defer service.refreshLogins()
	if supported && !daemon {
		if err := service.config.Desktop.SetDaemonLogin(ctx, true); err != nil {
			return err
		}
	}
	return service.config.Desktop.SetTrayLogin(true)
}

// readForm reads a setup string, or else an address and a code. An empty
// address keeps the current server.
func readForm(form tray.Connection, server string) setup.String {
	if typed, ok := setup.Parse(form.Server); ok {
		return typed
	}
	address := strings.TrimRight(strings.TrimSpace(form.Server), "/")
	return setup.String{Server: cmp.Or(address, server), Code: strings.TrimSpace(form.Code)}
}

func connectText(server string) string {
	text := "Paste the setup string of \"keerelay-server code\" on the server. Or type the server address and the code."
	if server != "" {
		text = "Current server: " + server + ". To keep it, click Connect. " +
			"For another server or a new code, paste the setup string of \"keerelay-server code\"."
	}
	return text
}

// link connects the device. It sends the code only if it is necessary.
// If the system does not trust the certificate, it asks the user.
func (service *Service) link(ctx context.Context, link setup.Link) error {
	connect := func(link setup.Link) error {
		return service.unlocked(ctx, func() error { return service.config.Daemon.Connect(ctx, link) })
	}
	code := link.Code
	link.Code = ""
	err := connect(link)
	if errors.Is(err, replica.ErrNoToken) && code != "" {
		link.Code = code
		err = connect(link)
	}
	if errors.Is(err, replica.ErrCertificate) {
		link.Code = code
		if link, err = service.trust(ctx, link, err); err != nil {
			return err
		}
		err = connect(link)
	}
	if err == nil {
		service.refreshHealth(ctx)
	}
	return err
}

// trust asks the user to compare the hash of a certificate that the system
// does not trust. The user can also select the file of the certificate.
func (service *Service) trust(ctx context.Context, link setup.Link, err error) (setup.Link, error) {
	var untrusted setup.Untrusted
	if errors.As(err, &untrusted) {
		same, err := service.config.Dialogs.Ask(ctx, tray.Question{
			Title: "Certificate", First: "It is the same", Second: "Select the file…", Cancel: "Cancel",
			Text: "The system does not trust the certificate of the server. Its hash is:\n\n" + untrusted.Hash +
				"\n\nCompare it with the \"Certificate\" line of \"keerelay-server code\" on the server. " +
				"Another hash means that somebody can be between you and the server.",
		})
		if err != nil || same {
			link.Hash = untrusted.Hash
			return link, err
		}
	}
	link.CAFile, err = service.config.Dialogs.File(ctx, "Certificate of the server, for example cert.pem", false)
	return link, err
}

// selectDatabase returns the path for the database, and if it is for a
// download. The first device uploads, each other device downloads.
func (service *Service) selectDatabase(ctx context.Context, problem string) (path string, created bool, err error) {
	revs, err := service.config.Daemon.Revisions(ctx)
	if err != nil {
		return "", false, err
	}
	question := tray.DatabaseQuestion(len(revs) > 0, problem)
	first, err := service.config.Dialogs.Ask(ctx, question)
	if err != nil {
		return "", false, err
	}
	created = first && len(revs) > 0
	path, err = service.config.Dialogs.File(ctx, "KeePass database", created)
	return path, created, err
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"time"

	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/app/daemon"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
)

// maxShown is the longest value in a conflict, in characters.
const maxShown = 200

// desk answers the commands of the socket. The daemon does the automatic
// sync. The desk does what the user asks for.
type desk struct {
	program *program
	linked  linkedVault
	service *daemon.Service
	stop    func()
	started time.Time
	// copySet is nil in the daemon of a copy.
	copySet *copySet
}

// answer runs one command and puts its data into the response.
type answer func(desk desk, ctx context.Context, request ipc.Request, response *ipc.Response) error

var answers = map[string]answer{
	ipc.Status: func(desk, context.Context, ipc.Request, *ipc.Response) error { return nil },
	ipc.Sync: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		desk.service.Sync()
		return nil
	},
	ipc.SyncNow: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		desk.service.SyncNow()
		return nil
	},
	ipc.Pause: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		return desk.service.Pause()
	},
	ipc.Resume: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		return desk.service.Resume()
	},
	ipc.Unlock: func(desk desk, ctx context.Context, request ipc.Request, _ *ipc.Response) error {
		return desk.service.Unlock(ctx, request.Password)
	},
	ipc.Lock: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		desk.service.Lock()
		return nil
	},
	ipc.Stop: func(desk desk, _ context.Context, _ ipc.Request, _ *ipc.Response) error {
		desk.stop()
		return nil
	},
	ipc.Wait: func(desk desk, ctx context.Context, request ipc.Request, _ *ipc.Response) error {
		desk.service.Wait(ctx, request.After)
		return nil
	},
	ipc.Health: desk.health, ipc.Conflicts: desk.conflicts, ipc.Resolve: desk.resolve,
	ipc.Revisions: desk.revisions, ipc.Restore: desk.restore,
	ipc.Others: desk.others, ipc.Connect: desk.connect, ipc.Copies: desk.copies, ipc.Leave: desk.leave,
}

// handle implements ipc.Handler.
func (desk desk) handle(ctx context.Context, request ipc.Request) (ipc.Response, error) {
	var response ipc.Response
	err := ipc.ErrCommand
	if run, ok := answers[request.Command]; ok {
		err = run(desk, ctx, request, &response)
	}
	// This does not wait, because the numbers start at 1.
	response.Report, response.Number = desk.service.Wait(ctx, 0)
	return response, err
}

// health also answers if the settings are not complete.
func (desk desk) health(_ context.Context, _ ipc.Request, response *ipc.Response) error {
	config, err := desk.program.config()
	if err != nil {
		config, _ = desk.program.store.LoadConfig()
	}
	device, _ := desk.program.store.LoadDevice()
	response.Health = &status.Health{
		Started: desk.started, Process: os.Getpid(), Live: desk.service.Live(), Unlocked: desk.linked.keys.ready(),
		ConfigFile: desk.program.store.ConfigPath(), Server: config.Server, Database: config.Database,
		DeviceName: device.Name, DeviceID: device.DeviceID, Version: buildVersion(),
	}
	return nil
}

// withLock waits for a running sync. After the call, the daemon looks at
// the new state.
func (desk desk) withLock(ctx context.Context, call func() error) error {
	unlock, err := desk.program.waitLock(ctx)
	if err != nil {
		return err
	}
	defer desk.service.Sync()
	defer unlock()
	return call()
}

// vault returns the use cases with the password of the daemon. They never
// ask in a terminal.
func (desk desk) vault(ctx context.Context, config replica.Config) (client.Service, error) {
	service, err := desk.program.service(ctx, config)
	service.Databases = &kdbxfile.Unlocker{Ask: desk.linked.keys.ask(config), Ready: desk.linked.keys.ready}
	return service, err
}

func (desk desk) conflicts(ctx context.Context, _ ipc.Request, response *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		config, err := desk.program.config()
		if err != nil {
			return err
		}
		service := desk.program.offline(ctx, config)
		service.Databases = &kdbxfile.Unlocker{Ask: desk.linked.keys.ask(config), Ready: desk.linked.keys.ready}
		return service.ShowConflicts(func(items []merge.Comparison) error {
			state, err := desk.program.store.Load()
			if err != nil {
				return err
			}
			for _, item := range items {
				if state.Conflict.Choices[replica.KeyOf(item.Conflict)] == "" {
					response.Conflicts = append(response.Conflicts, item.Redacted(maxShown))
				}
			}
			return response.Check()
		})
	})
}

func (desk desk) resolve(ctx context.Context, request ipc.Request, _ *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		config, err := desk.program.config()
		if err != nil {
			return err
		}
		_, err = desk.program.offline(ctx, config).Resolve(request.Choices)
		return err
	})
}

// revisions also works before the user selects a database.
func (desk desk) revisions(ctx context.Context, _ ipc.Request, response *ipc.Response) error {
	config, err := desk.program.store.LoadConfig()
	if err != nil {
		return err
	}
	if config, err = desk.program.reachable(config); err != nil {
		return err
	}
	service, err := desk.vault(ctx, config)
	if err != nil {
		return err
	}
	response.Revisions, err = service.Remote.Revisions(ctx)
	return err
}

func (desk desk) restore(ctx context.Context, request ipc.Request, _ *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		config, err := desk.program.config()
		if err != nil {
			return err
		}
		service, err := desk.vault(ctx, config)
		if err != nil {
			return err
		}
		result, err := service.Restore(ctx, request.Revision, request.SHA256)
		if err == nil && result.Conflict != nil {
			return replica.ErrUnresolved
		}
		return err
	})
}

// others returns the number of other active devices on the server.
func (desk desk) others(ctx context.Context, _ ipc.Request, response *ipc.Response) error {
	config, err := desk.program.config()
	if err != nil {
		return err
	}
	token, err := desk.program.account().Token(config.Server)
	if err != nil {
		return err
	}
	server, err := desk.program.connect(config, token)
	if err != nil {
		return err
	}
	count, err := server.Others(ctx)
	response.Others = &count
	return err
}

// connect does the steps of init. It writes the server only after the
// server accepted a token. Without a database, it only registers.
func (desk desk) connect(ctx context.Context, request ipc.Request, _ *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		config, err := desk.configure(ctx, request)
		if err != nil || config.Database == "" {
			return err
		}
		service, err := desk.vault(ctx, config)
		if err != nil {
			return err
		}
		// The daemon also does this sync with all its checks.
		_, err = service.Setup(ctx, client.Options{Background: true})
		return errors.Join(err, desk.saveDatabase(request.Database, config.Database, err == nil))
	})
}

// saveDatabase writes the path of the database. After a failed setup, it
// does this only for a linked file. So the user can select another file.
func (desk desk) saveDatabase(typed, path string, ready bool) error {
	if typed == "" {
		return nil
	}
	if state, err := desk.program.store.Load(); !ready && (err != nil || state.Database != path) {
		return nil
	}
	config, err := desk.program.store.LoadConfig()
	if err != nil {
		return err
	}
	config.Database = typed
	return desk.program.store.SaveConfig(config)
}

// configure enrolls the device with the new settings. It writes them
// without the database.
func (desk desk) configure(ctx context.Context, request ipc.Request) (replica.Config, error) {
	old, err := desk.program.store.LoadConfig()
	if err != nil {
		return old, err
	}
	changed := old
	changed.Server = cmp.Or(request.Server, old.Server)
	changed.Database = cmp.Or(request.Database, old.Database)
	changed.CAFile = cmp.Or(request.CAFile, old.CAFile)
	if request.Hash != "" {
		if err := desk.program.pinned(ctx, &changed, request.Hash); err != nil {
			return old, err
		}
	}
	check := desk.program.checked
	if changed.Database == "" {
		check = desk.program.reachable
	}
	config, err := check(changed)
	if err != nil {
		return config, err
	}
	err = desk.enroll(ctx, config, request.Code)
	if errors.Is(err, replica.ErrCertificate) && request.Hash == "" {
		err = desk.program.untrusted(ctx, config.Server, err)
	}
	changed.Database = old.Database
	if err != nil || changed == old {
		return config, err
	}
	return config, desk.program.store.SaveConfig(changed)
}

// enroll returns replica.ErrNoToken if the server does not accept the
// stored token and the request has no code.
func (desk desk) enroll(ctx context.Context, config replica.Config, code string) error {
	server, err := desk.program.connect(config, "")
	if err != nil {
		return err
	}
	account := desk.program.account()
	account.Server = server
	ready, err := account.Ready(ctx, config.Server)
	if err != nil || ready {
		return err
	}
	if code == "" {
		return replica.ErrNoToken
	}
	_, err = account.Enroll(ctx, config.Server, desk.program.deviceName(), code)
	return err
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"cmp"
	"context"
	"os"
	"time"

	"github.com/403-html/keerelay/adapter/httpclient"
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
	ipc.Devices: desk.devices, ipc.Revoke: desk.revoke, ipc.Connect: desk.connect,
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
		DeviceName: device.Name, DeviceID: device.DeviceID,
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

func (desk desk) revisions(ctx context.Context, _ ipc.Request, response *ipc.Response) error {
	config, err := desk.program.config()
	if err != nil {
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

func (desk desk) devices(ctx context.Context, request ipc.Request, response *ipc.Response) error {
	server, err := desk.admin(request.Server)
	if err != nil {
		return err
	}
	response.Devices, err = server.Devices(ctx, request.Token)
	return err
}

func (desk desk) revoke(ctx context.Context, request ipc.Request, _ *ipc.Response) error {
	server, err := desk.admin(request.Server)
	if err != nil {
		return err
	}
	return server.Revoke(ctx, request.Token, request.DeviceID)
}

// admin returns a connection for the calls with the admin token. The token
// is for one server, and the settings possibly have another one now.
func (desk desk) admin(expected string) (*httpclient.Client, error) {
	config, err := desk.program.config()
	if err != nil {
		return nil, err
	}
	if address, err := httpclient.Address(expected); err != nil || address != config.Server {
		return nil, replica.ErrOtherServer
	}
	return desk.program.connect(config, "")
}

// connect does the steps of init. It writes the settings only after the
// server accepted a token.
func (desk desk) connect(ctx context.Context, request ipc.Request, _ *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		config, err := desk.configure(ctx, request)
		if err != nil {
			return err
		}
		service, err := desk.vault(ctx, config)
		if err != nil {
			return err
		}
		// The daemon also does this sync with all its checks.
		_, err = service.Setup(ctx, client.Options{Background: true})
		return err
	})
}

// configure enrolls the device with the new settings and writes them.
func (desk desk) configure(ctx context.Context, request ipc.Request) (replica.Config, error) {
	old, err := desk.program.store.LoadConfig()
	if err != nil {
		return old, err
	}
	changed := old
	changed.Server = cmp.Or(request.Server, old.Server)
	changed.Database = cmp.Or(request.Database, old.Database)
	config, err := desk.program.checked(changed)
	if err != nil {
		return config, err
	}
	if err := desk.enroll(ctx, config, request.Token); err != nil || changed == old {
		return config, err
	}
	return config, desk.program.store.SaveConfig(changed)
}

// enroll returns replica.ErrNoToken if the server does not accept the
// stored token and the request has none.
func (desk desk) enroll(ctx context.Context, config replica.Config, token string) error {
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
	if token == "" {
		return replica.ErrNoToken
	}
	host, _ := os.Hostname()
	_, err = account.Enroll(ctx, config.Server, host, token)
	return err
}

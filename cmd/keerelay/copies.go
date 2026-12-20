// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/403-html/keerelay/adapter/devicestore"
	"github.com/403-html/keerelay/adapter/ipc"
	"github.com/403-html/keerelay/core/replica"
)

// copyFlag selects another copy for one command.
const copyFlag = "-copy"

// splitCopy removes "-copy <name>" or "-copy=<name>" from the start of
// the arguments.
func splitCopy(args []string) (string, []string, error) {
	if len(args) == 0 {
		return "", args, nil
	}
	name, ok := strings.CutPrefix(args[0], copyFlag+"=")
	switch {
	case ok:
		args = args[1:]
	case args[0] == copyFlag && len(args) > 1:
		name, args = args[1], args[2:]
	case args[0] == copyFlag:
		return "", nil, errors.New("-copy needs a name")
	default:
		return "", args, nil
	}
	if !replica.ValidCopy(name) {
		return "", nil, fmt.Errorf("the name of a copy has 1 to 32 lowercase letters, digits and hyphens, not %q", name)
	}
	return name, args, nil
}

// useCopy selects the store of the copy. Only init makes a new copy.
func (program *program) useCopy(command string) error {
	program.store = program.home
	if program.copyName == "" {
		return nil
	}
	names, err := program.home.Copies()
	if err != nil {
		return err
	}
	switch {
	case slices.Contains(names, program.copyName):
	case command != "init":
		return fmt.Errorf("there is no copy %q. Run \"keerelay -copy %s init\"", program.copyName, program.copyName)
	case len(names)+1 >= replica.MaxCopies:
		return fmt.Errorf("there are already %d copies", replica.MaxCopies)
	}
	program.store = program.home.Copy(program.copyName)
	program.newCopy = !slices.Contains(names, program.copyName)
	return nil
}

// others returns the stores of the other copies on this computer.
func (program *program) others() ([]devicestore.Store, error) {
	names, err := program.home.Copies()
	stores := []devicestore.Store{program.home}
	for _, name := range names {
		stores = append(stores, program.home.Copy(name))
	}
	return slices.DeleteFunc(stores, func(store devicestore.Store) bool { return store.Dir == program.store.Dir }), err
}

// checkShared refuses a database that another copy uses. Two merge bases
// for one file would undo the changes of each other.
func (program *program) checkShared(database string) error {
	stores, err := program.others()
	if err != nil {
		return err
	}
	for _, store := range stores {
		other := *program
		other.store = store
		config, err := store.LoadConfig()
		if err != nil {
			continue
		}
		path, err := other.expand(config.Database)
		if err == nil && config.Database != "" && sameFile(path, database) {
			return fmt.Errorf("%s is already the database of the settings in %s", database, store.ConfigPath())
		}
	}
	return nil
}

func sameFile(left, right string) bool {
	if filepath.Clean(left) == filepath.Clean(right) {
		return true
	}
	leftInfo, leftErr := os.Stat(left)
	rightInfo, rightErr := os.Stat(right)
	return leftErr == nil && rightErr == nil && os.SameFile(leftInfo, rightInfo)
}

// tellHome asks the main daemon to start or to stop the daemon of a copy.
// The main daemon is possibly not running.
func (program *program) tellHome(ctx context.Context, request ipc.Request) error {
	if program.copyName == "" {
		return nil
	}
	request.Command, request.Copy = ipc.Copies, program.copyName
	_, err := ipc.Call(ctx, filepath.Join(program.home.Dir, ipc.DirName), request)
	return err
}

// removeCopy deletes the settings of a copy after a reset. The main
// daemon first stops the daemon of the copy.
func (program *program) removeCopy(ctx context.Context) error {
	err := program.tellHome(ctx, ipc.Request{Remove: true})
	if errors.Is(err, ipc.ErrNotRunning) {
		err = program.home.RemoveCopy(program.copyName)
	}
	if err == nil {
		program.printf("The settings of copy %q are removed.\n", program.copyName)
	}
	return err
}

// copySet runs a daemon for each copy in the main daemon.
type copySet struct {
	main   *program
	noTime bool
	// serve is program.serve. A field breaks the cycle with the answers.
	serve func(ctx context.Context, program *program, noTime bool, copies *copySet, ready func()) error
	ctx   context.Context
	group sync.WaitGroup

	lock    sync.Mutex
	running map[string]*runner
}

// runner is the daemon of one copy.
type runner struct {
	stop  func()
	ready chan struct{}
	done  chan struct{}
}

// scan starts a daemon for each new copy and stops it for each removed copy.
func (set *copySet) scan() ([]string, error) {
	names, err := set.main.home.Copies()
	if err != nil {
		return nil, err
	}
	set.lock.Lock()
	defer set.lock.Unlock()
	for name, running := range set.running {
		if !slices.Contains(names, name) {
			running.stop()
			delete(set.running, name)
		}
	}
	for _, name := range names {
		if set.running[name] == nil {
			set.start(name)
		}
	}
	return names, nil
}

// start needs the lock.
func (set *copySet) start(name string) {
	ctx, stop := context.WithCancel(set.ctx)
	running := &runner{stop: stop, ready: make(chan struct{}), done: make(chan struct{})}
	if set.running == nil {
		set.running = map[string]*runner{}
	}
	set.running[name] = running
	copied := *set.main
	copied.copyName, copied.store = name, set.main.home.Copy(name)
	set.group.Go(func() {
		defer close(running.done)
		ready := sync.OnceFunc(func() { close(running.ready) })
		defer ready()
		if err := set.serve(ctx, &copied, set.noTime, nil, ready); err != nil {
			newLog(set.main.errs, set.noTime, name).Failed("copy", err)
		}
	})
}

// add makes the directory of a new copy and waits for its socket.
func (set *copySet) add(ctx context.Context, name string) error {
	names, err := set.main.home.Copies()
	if err != nil || slices.Contains(names, name) {
		return err
	}
	if len(names)+1 >= replica.MaxCopies {
		return fmt.Errorf("there are already %d copies", replica.MaxCopies)
	}
	if err := set.main.home.Copy(name).MakeDir(); err != nil {
		return err
	}
	if _, err := set.scan(); err != nil {
		return err
	}
	set.lock.Lock()
	running := set.running[name]
	set.lock.Unlock()
	select {
	case <-running.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// remove stops the daemon of a copy and deletes its directory.
func (set *copySet) remove(name string) error {
	set.lock.Lock()
	running := set.running[name]
	delete(set.running, name)
	set.lock.Unlock()
	if running != nil {
		running.stop()
		<-running.done
	}
	return set.main.home.RemoveCopy(name)
}

// copies starts, adds or removes the daemons of the copies.
func (desk desk) copies(ctx context.Context, request ipc.Request, response *ipc.Response) error {
	if desk.copySet == nil {
		return errors.New("only the main daemon manages the copies")
	}
	var err error
	switch {
	case request.Copy == "" && request.Remove, request.Copy != "" && !replica.ValidCopy(request.Copy):
		err = fmt.Errorf("%q is not a name of a copy", request.Copy)
	case request.Remove:
		err = desk.copySet.remove(request.Copy)
	case request.Copy != "":
		err = desk.copySet.add(ctx, request.Copy)
	}
	names, scanErr := desk.copySet.scan()
	response.Copies = names
	return errors.Join(err, scanErr)
}

// leave revokes a copy and forgets it. The main directory has the other
// copies, so it stays without a server and a database.
func (desk desk) leave(ctx context.Context, _ ipc.Request, response *ipc.Response) error {
	return desk.withLock(ctx, func() error {
		device, leaveErr, err := desk.program.unregister(ctx)
		if leaveErr != nil && err == nil {
			response.Warning = fmt.Sprintf("The server did not revoke device %s: %v. "+
				"On the server, run \"keerelay-server revoke %s\".", device.DeviceID, leaveErr, device.DeviceID)
		}
		if err != nil && !errors.Is(err, replica.ErrNotConfigured) {
			return err
		}
		if desk.program.copyName != "" {
			return nil
		}
		config, err := desk.program.store.LoadConfig()
		if err != nil {
			return err
		}
		config.Server, config.Database = "", ""
		return desk.program.store.SaveConfig(config)
	})
}

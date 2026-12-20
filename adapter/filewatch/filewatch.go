// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package filewatch reports changes of a file. It watches the directory,
// because a program can replace the file when it saves.
package filewatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fsnotify/fsnotify"
)

// errMoved ends a watch when the paths or the directories are different.
var errMoved = errors.New("the watched directory changed")

// Watcher watches a set of files.
type Watcher struct {
	// Paths returns the files to watch. The answer can change.
	Paths func() []string
	// Changed runs after each event for one of the files. It must be fast.
	Changed func()
	// Failed gets each new problem with the watch.
	Failed func(err error)
	// Recheck is the time between two checks of the directories.
	Recheck time.Duration
}

// Run watches until the context ends. It starts again if a directory is
// missing or if another directory takes its place.
func (watcher Watcher) Run(ctx context.Context) {
	last := ""
	for ctx.Err() == nil {
		err := watcher.watch(ctx)
		if ctx.Err() != nil || errors.Is(err, errMoved) {
			continue
		}
		if err.Error() != last {
			last = err.Error()
			watcher.Failed(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(watcher.Recheck):
		}
	}
}

func (watcher Watcher) watch(ctx context.Context) error {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer func() { _ = notifier.Close() }()
	files := targets(watcher.Paths())
	dirs, err := directories(files)
	if err != nil {
		return err
	}
	for dir := range dirs {
		if err := notifier.Add(dir); err != nil {
			return err
		}
	}
	// A change before this point has no event.
	watcher.Changed()
	return watcher.follow(ctx, notifier, files, dirs)
}

// follow reports the events until the watch is not valid.
func (watcher Watcher) follow(ctx context.Context, notifier *fsnotify.Watcher, files []string, dirs map[string]os.FileInfo) error {
	ticker := time.NewTicker(watcher.Recheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event := <-notifier.Events:
			if slices.Contains(files, filepath.Clean(event.Name)) {
				watcher.Changed()
			}
		case err := <-notifier.Errors:
			// For example, the queue was too small and events are missing.
			return err
		case <-ticker.C:
			if !slices.Equal(files, targets(watcher.Paths())) || moved(dirs) {
				return errMoved
			}
		}
	}
}

// targets returns the files and the targets of symbolic links.
func targets(paths []string) []string {
	var files []string
	for _, path := range paths {
		files = append(files, filepath.Clean(path))
		if target, err := filepath.EvalSymlinks(path); err == nil && target != filepath.Clean(path) {
			files = append(files, target)
		}
	}
	return files
}

func directories(files []string) (map[string]os.FileInfo, error) {
	dirs := map[string]os.FileInfo{}
	for _, file := range files {
		dir := filepath.Dir(file)
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		dirs[dir] = info
	}
	return dirs, nil
}

// moved reports if a path now leads to another directory, for example
// after a drive is mounted again.
func moved(dirs map[string]os.FileInfo) bool {
	for dir, old := range dirs {
		info, err := os.Stat(dir)
		if err != nil || !os.SameFile(info, old) {
			return true
		}
	}
	return false
}

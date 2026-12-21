// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package fsstore stores revisions and devices in a directory, with
// JSON metadata. Each write is atomic, so a crash leaves no part files.
package fsstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/core/vault"
)

// File names and permissions of the store.
const (
	revisionDir = "revisions"
	devicesFile = "devices.json"
	blobExt     = ".kdbx"
	metaExt     = ".json"
	tmpMarker   = ".tmp-"
	numberWidth = 20
	formatV1    = 1
	dirMode     = 0o700
	fileMode    = 0o600
	decimalBase = 10
	numberBits  = 64
)

// ErrExists is returned when a revision exists already. Revisions are
// immutable.
var ErrExists = errors.New("revision exists already")

// Revisions stores each revision as a .kdbx file and a .json file.
// The .json file is written last, so it marks a complete revision.
type Revisions struct {
	Dir string
}

// revisionFile is the JSON metadata file of a revision.
type revisionFile struct {
	Format int `json:"format"`
	vault.Revision
}

func (store Revisions) dir() string { return filepath.Join(store.Dir, revisionDir) }

func (store Revisions) path(number uint64, ext string) string {
	name := fmt.Sprintf("%0*d%s", numberWidth, number, ext)
	return filepath.Join(store.dir(), name)
}

// Recover makes the directory, and removes temporary files and data
// files without metadata. Those are the remains of interrupted writes.
func (store Revisions) Recover() error {
	if err := os.MkdirAll(store.dir(), dirMode); err != nil {
		return err
	}
	if err := removeTemp(store.Dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(store.dir())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := store.recoverEntry(entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

func (store Revisions) recoverEntry(name string) error {
	path := filepath.Join(store.dir(), name)
	if strings.Contains(name, tmpMarker) {
		return os.Remove(path)
	}
	base, ok := strings.CutSuffix(name, blobExt)
	if !ok {
		return nil
	}
	if _, err := os.Stat(filepath.Join(store.dir(), base+metaExt)); errors.Is(err, os.ErrNotExist) {
		return os.Remove(path)
	}
	return nil
}

// List returns the metadata of all complete revisions.
func (store Revisions) List() ([]vault.Revision, error) {
	entries, err := os.ReadDir(store.dir())
	if err != nil {
		return nil, err
	}
	var revs []vault.Revision
	for _, entry := range entries {
		base, ok := strings.CutSuffix(entry.Name(), metaExt)
		if !ok || strings.Contains(base, tmpMarker) {
			continue
		}
		rev, err := store.readMeta(base)
		if err != nil {
			return nil, err
		}
		revs = append(revs, rev)
	}
	return revs, nil
}

func (store Revisions) readMeta(base string) (vault.Revision, error) {
	number, err := strconv.ParseUint(base, decimalBase, numberBits)
	if err != nil {
		return vault.Revision{}, fmt.Errorf("revision file %s: %w", base, err)
	}
	var meta revisionFile
	if err := readJSON(store.path(number, metaExt), &meta); err != nil {
		return vault.Revision{}, err
	}
	if meta.Format != formatV1 || meta.Number != number {
		return vault.Revision{}, fmt.Errorf("revision file %s: bad format or number", base)
	}
	return meta.Revision, nil
}

// Read returns the data of a revision.
func (store Revisions) Read(number uint64) ([]byte, error) {
	data, err := os.ReadFile(store.path(number, blobExt))
	if errors.Is(err, os.ErrNotExist) {
		return nil, vault.ErrNotFound
	}
	return data, err
}

// Write stores a new revision. It writes the data first and the
// metadata last, each with an atomic rename.
func (store Revisions) Write(rev vault.Revision, data []byte) error {
	metaPath := store.path(rev.Number, metaExt)
	if _, err := os.Stat(metaPath); err == nil {
		return fmt.Errorf("%w: %d", ErrExists, rev.Number)
	}
	err := atomicfile.Write(store.path(rev.Number, blobExt), func(out io.Writer) error {
		_, err := out.Write(data)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(metaPath, revisionFile{Format: formatV1, Revision: rev})
}

// Delete removes a revision. It removes the metadata first, so that an
// interrupted delete leaves a data file that Recover removes. A missing
// file is not an error, so that a cleanup can run again.
func (store Revisions) Delete(number uint64) error {
	for _, ext := range []string{metaExt, blobExt} {
		if err := os.Remove(store.path(number, ext)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Devices stores the device list in one JSON file.
type Devices struct {
	Dir string
}

// devicesDoc is the JSON file of the device list.
type devicesDoc struct {
	Format  int            `json:"format"`
	Devices []vault.Device `json:"devices"`
}

// Load returns the device list. A missing file is an empty list.
func (store Devices) Load() ([]vault.Device, error) {
	var doc devicesDoc
	err := readJSON(filepath.Join(store.Dir, devicesFile), &doc)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil && doc.Format != formatV1 {
		err = fmt.Errorf("%s: unknown format %d", devicesFile, doc.Format)
	}
	return doc.Devices, err
}

// Save replaces the device list with an atomic write.
func (store Devices) Save(devices []vault.Device) error {
	if err := os.MkdirAll(store.Dir, dirMode); err != nil {
		return err
	}
	return writeJSON(filepath.Join(store.Dir, devicesFile), devicesDoc{Format: formatV1, Devices: devices})
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func writeJSON(path string, value any) error {
	return atomicfile.Write(path, func(out io.Writer) error {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	})
}

// removeTemp removes temporary files in dir, for example of devices.json.
func removeTemp(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.Contains(entry.Name(), tmpMarker) {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package devicestore keeps the configuration, the sync state and the
// encrypted snapshots of a device in one private directory.
package devicestore

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/403-html/keerelay/adapter/atomicfile"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/status"
	"github.com/403-html/keerelay/core/vault"
)

// EnvDir is the environment variable for another directory.
const EnvDir = "KEERELAY_CONFIG_DIR"

// Find returns the configuration directory of the user.
func Find(getenv func(string) string) (string, error) {
	if dir := getenv(EnvDir); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keerelay"), nil
}

// Names and permissions of the files in the directory.
const (
	configFile  = "config.yaml"
	deviceFile  = "device.json"
	stateFile   = "state.json"
	reportFile  = "daemon.json"
	snapshotDir = "snapshots"
	snapshotExt = ".kdbx"
	dirMode     = 0o700
	othersWrite = 0o022
)

// copiesDir has one directory for each other copy on this computer.
const copiesDir = "copies"

// ErrRegistered means that a copy still has a registration.
var ErrRegistered = errors.New("the copy is still registered, run \"keerelay -copy <name> reset\" first")

// Store implements the client.States, client.Devices and daemon.Records ports.
type Store struct {
	Dir string
}

// CheckDir refuses a directory that other users can write. They could
// replace the settings there and send the token to another server.
func (store Store) CheckDir() error {
	info, err := os.Stat(store.Dir)
	if err != nil {
		return err
	}
	// Windows has no such mode. The user profile protects the directory.
	if runtime.GOOS != "windows" && info.Mode().Perm()&othersWrite != 0 {
		return fmt.Errorf("other users can write to %s, run chmod 700 on it", store.Dir)
	}
	return nil
}

// MakeDir makes the directory if it is missing, and checks it.
func (store Store) MakeDir() error {
	if err := os.MkdirAll(store.Dir, dirMode); err != nil {
		return err
	}
	return store.CheckDir()
}

// LoadConfig returns the settings of the user. Without a file, they are
// empty. An unknown key is an error, because it is possibly a typo.
func (store Store) LoadConfig() (replica.Config, error) {
	var config replica.Config
	data, err := os.ReadFile(store.ConfigPath())
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil && !errors.Is(err, io.EOF) {
		return config, fmt.Errorf("%s: %w", store.ConfigPath(), err)
	}
	return config, nil
}

// SaveConfig writes the settings.
func (store Store) SaveConfig(config replica.Config) error {
	data, err := yaml.Marshal(config)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(store.Dir, dirMode); err != nil {
		return err
	}
	return atomicfile.Write(store.ConfigPath(), func(out io.Writer) error {
		_, err := out.Write(data)
		return err
	})
}

// certificateFile is the certificate of a server that the device checked
// with the setup string.
const certificateFile = "server.pem"

// SaveCertificate writes a certificate in DER as PEM, and returns its
// path for replica.Config.CAFile.
func (store Store) SaveCertificate(certificate []byte) (string, error) {
	if err := os.MkdirAll(store.Dir, dirMode); err != nil {
		return "", err
	}
	path := filepath.Join(store.Dir, certificateFile)
	return path, atomicfile.Write(path, func(out io.Writer) error {
		return pem.Encode(out, &pem.Block{Type: "CERTIFICATE", Bytes: certificate})
	})
}

// ConfigPath is the path of the file with the settings.
func (store Store) ConfigPath() string { return filepath.Join(store.Dir, configFile) }

// LoadDevice returns the registration, or replica.ErrNotConfigured.
func (store Store) LoadDevice() (replica.Device, error) {
	var device replica.Device
	err := store.read(deviceFile, &device, replica.ErrNotConfigured)
	return device, err
}

// SaveDevice writes the registration. It has no token.
func (store Store) SaveDevice(device replica.Device) error {
	return store.write(deviceFile, device)
}

// DeleteDevice removes the registration.
func (store Store) DeleteDevice() error {
	return os.Remove(filepath.Join(store.Dir, deviceFile))
}

// LoadReport returns the last report of the daemon. Without a report, it
// is empty.
func (store Store) LoadReport() (status.Report, error) {
	var report status.Report
	err := store.read(reportFile, &report, nil)
	return report, err
}

// SaveReport writes the report of the daemon.
func (store Store) SaveReport(report status.Report) error {
	return store.write(reportFile, report)
}

// Load returns the sync state, or replica.ErrNotLinked.
func (store Store) Load() (replica.State, error) {
	var state replica.State
	if err := store.read(stateFile, &state, replica.ErrNotLinked); err != nil {
		return state, err
	}
	if state.Version != replica.StateVersion {
		return state, fmt.Errorf("%s: unknown version %d", stateFile, state.Version)
	}
	return state, nil
}

// Save writes the state and then removes the snapshots without a use.
func (store Store) Save(state replica.State) error {
	if err := store.write(stateFile, state); err != nil {
		return err
	}
	return store.removeSnapshots(state.Snapshots())
}

// Delete removes the state and all snapshots, if there are any.
func (store Store) Delete() error {
	err := os.Remove(filepath.Join(store.Dir, stateFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.RemoveAll(filepath.Join(store.Dir, snapshotDir))
}

// Snapshot returns an encrypted snapshot. It checks the digest and
// returns replica.ErrBaseLost if the snapshot is missing or damaged.
func (store Store) Snapshot(sha string) ([]byte, error) {
	data, err := os.ReadFile(store.snapshotPath(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil, replica.ErrBaseLost
	}
	if err != nil {
		return nil, err
	}
	if vault.Sum(data) != sha {
		return nil, replica.ErrBaseLost
	}
	return data, nil
}

// SaveSnapshot writes an encrypted snapshot under its digest.
func (store Store) SaveSnapshot(data []byte) error {
	if err := os.MkdirAll(filepath.Join(store.Dir, snapshotDir), dirMode); err != nil {
		return err
	}
	return atomicfile.Write(store.snapshotPath(vault.Sum(data)), func(out io.Writer) error {
		_, err := out.Write(data)
		return err
	})
}

func (store Store) snapshotPath(sha string) string {
	return filepath.Join(store.Dir, snapshotDir, sha+snapshotExt)
}

func (store Store) removeSnapshots(needed map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(store.Dir, snapshotDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if needed[strings.TrimSuffix(entry.Name(), snapshotExt)] {
			continue
		}
		if err := os.Remove(filepath.Join(store.Dir, snapshotDir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// read decodes a JSON file. A damaged file is an error. It never counts
// as a missing file, because a new state could lose the merge base.
func (store Store) read(name string, value any, missing error) error {
	data, err := os.ReadFile(filepath.Join(store.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return missing
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (store Store) write(name string, value any) error {
	if err := os.MkdirAll(store.Dir, dirMode); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(store.Dir, name), func(out io.Writer) error {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	})
}

// Copy returns the store of another copy. The name must be valid, see
// replica.ValidCopy.
func (store Store) Copy(name string) Store {
	return Store{Dir: filepath.Join(store.Dir, copiesDir, name)}
}

// Copies returns the names of the other copies, in order.
func (store Store) Copies() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(store.Dir, copiesDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && replica.ValidCopy(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// RemoveCopy deletes the directory of a copy without a registration. The
// database of the copy stays.
func (store Store) RemoveCopy(name string) error {
	if !replica.ValidCopy(name) {
		return fmt.Errorf("%q is not a name of a copy", name)
	}
	copied := store.Copy(name)
	if _, err := copied.LoadDevice(); !errors.Is(err, replica.ErrNotConfigured) {
		return errors.Join(ErrRegistered, err)
	}
	return os.RemoveAll(copied.Dir)
}

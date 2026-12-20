// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package atomicfile writes files so that a reader never sees a part of
// a file, and so that an output never replaces an input.
package atomicfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ErrSameFile is returned when an output path is also an input path.
var ErrSameFile = errors.New("output path is an input path")

// CheckOutput returns ErrSameFile if out is the same file as an input.
func CheckOutput(out string, inputs ...string) error {
	outAbs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	outInfo, outErr := os.Stat(out)
	for _, input := range inputs {
		inAbs, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		if inAbs == outAbs {
			return fmt.Errorf("%w: %s", ErrSameFile, out)
		}
		inInfo, inErr := os.Stat(input)
		if outErr == nil && inErr == nil && os.SameFile(outInfo, inInfo) {
			return fmt.Errorf("%w: %s", ErrSameFile, out)
		}
	}
	return nil
}

// Write writes a file with write, then renames it to path.
// On error, the old file at path stays as it was.
func Write(path string, write func(io.Writer) error) error {
	return WriteChecked(path, write, func(*os.File) error { return nil })
}

// WriteChecked is Write with a check directly before the rename. If the
// check fails, the old file stays. The check gets the temporary file.
func WriteChecked(path string, write func(io.Writer) error, check func(*os.File) error) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// After the rename, the temp file is gone and Remove does nothing.
	defer func() { _ = os.Remove(tmpName) }()
	if err := write(tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := check(tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	dirFile, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = dirFile.Close() }()
	// Some platforms cannot sync a directory. The rename is done already.
	_ = dirFile.Sync()
	return nil
}

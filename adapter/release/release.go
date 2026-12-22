// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package release downloads the client programs of a GitHub release and
// checks them.
package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Addresses of the releases on GitHub.
const (
	Files  = "https://github.com/403-html/KeeRelay/releases/download/"
	Newest = "https://api.github.com/repos/403-html/KeeRelay/releases/latest"
)

// Limits of a download, so that a wrong answer cannot fill the memory.
const (
	maxSums    = 64 << 10
	maxAnswer  = 8 << 20
	maxArchive = 100 << 20
	maxProgram = 200 << 20
	maxEntries = 100
	// programMode lets only the user run the unpacked programs.
	programMode = 0o700
	sumFields   = 2
)

// ErrChecksum means that the archive is not the one in SHA256SUMS.
var ErrChecksum = errors.New("the checksum of the download is wrong. " +
	"The release possibly changes right now, so try again in some minutes")

// errNotFound is the answer 404.
var errNotFound = errors.New("not found")

// Source is the place of the releases.
type Source struct {
	Client *http.Client
	// Files is the address of the files, before the tag. Newest is the
	// address that tells the newest version.
	Files, Newest string
}

// Fetch downloads the archive of a tag for a platform, for example
// "linux-amd64". It checks it and unpacks the programs into the directory.
func (source Source) Fetch(ctx context.Context, tag, platform, dir string, programs []string) error {
	name, base := "keerelay-"+tag+"-"+platform, source.Files+tag+"/"
	sums, err := source.get(ctx, base+"SHA256SUMS", maxSums)
	if err != nil {
		return err
	}
	archive, err := source.get(ctx, base+name+".tar.gz", maxArchive)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(archive)
	if want := sumOf(string(sums), name+".tar.gz"); want == "" || want != hex.EncodeToString(digest[:]) {
		return ErrChecksum
	}
	return unpack(archive, name, dir, programs)
}

func (source Source) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, err
	}
	response, err := source.Client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("download of %s: %w", address, errNotFound)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download of %s: %s", address, response.Status)
	}
	return readAll(response.Body, address, limit)
}

// readAll returns an error for more data than the limit.
func readAll(input io.Reader, name string, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("it is too large")
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

// sumOf returns the digest of a file in the output of sha256sum.
func sumOf(sums, file string) string {
	for _, line := range strings.Split(sums, "\n") {
		if fields := strings.Fields(line); len(fields) == sumFields && fields[1] == file {
			return fields[0]
		}
	}
	return ""
}

// unpack writes only the programs, so no path of the archive can leave
// the directory.
func unpack(archive []byte, name, dir string, programs []string) error {
	plain, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	files, missing := tar.NewReader(plain), slices.Clone(programs)
	for range maxEntries {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		index := slices.IndexFunc(missing, func(program string) bool { return header.Name == path.Join(name, program) })
		if index < 0 || header.Typeflag != tar.TypeReg {
			continue
		}
		data, err := readAll(files, header.Name, maxProgram)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, missing[index]), data, programMode); err != nil {
			return err
		}
		missing = slices.Delete(missing, index, index+1)
	}
	if len(missing) > 0 {
		return fmt.Errorf("the archive has no %s", strings.Join(missing, " and no "))
	}
	return nil
}

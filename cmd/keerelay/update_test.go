// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/403-html/keerelay/core/replica"
)

// edge serves a release with a script in place of the program.
func edge(t *testing.T, script string) handlerTransport {
	t.Helper()
	var archive bytes.Buffer
	plain := gzip.NewWriter(&archive)
	files := tar.NewWriter(plain)
	for _, name := range []string{trayProgram, helperProgram} {
		check(t, files.WriteHeader(&tar.Header{
			Name: "keerelay-edge-linux-" + runtime.GOARCH + "/" + name, Mode: programMode, Size: int64(len(script)),
		}))
		_, err := files.Write([]byte(script))
		check(t, err)
	}
	check(t, files.Close())
	check(t, plain.Close())
	return handlerTransport{http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "/releases/latest") {
			http.NotFound(writer, request)
			return
		}
		if strings.HasSuffix(request.URL.Path, "/SHA256SUMS") {
			_, _ = fmt.Fprintf(writer, "%x  keerelay-edge-linux-%s.tar.gz\n", sha256.Sum256(archive.Bytes()), runtime.GOARCH)
			return
		}
		_, _ = writer.Write(archive.Bytes())
	})}
}

// TestUpdate lets the new program install itself, but only over an
// installed program and only if it is another build.
func TestUpdate(t *testing.T) {
	machine := newInstaller(t)
	const script = "#!/bin/sh\necho \"new program: $1\"\n"
	var output bytes.Buffer
	program := machine.program(&output)
	program.home.Dir = machine.env[envDir]
	program.store = program.home
	check(t, program.home.MakeDir())
	check(t, program.home.SaveConfig(replica.Config{Server: serverURL, Database: "vault.kdbx"}))
	program.web = edge(t, script)
	unpacked, installed := filepath.Join(machine.unpacked, trayProgram), filepath.Join(machine.bin, trayProgram)
	machine.unpack(trayProgram, "old")
	machine.unpack(helperProgram, "old")
	machine.install(machine.unpacked)
	if err := program.updateFrom(t.Context(), "", unpacked, machine.home); err == nil || output.Len() != 0 {
		t.Errorf("update of a program that is not installed: %v, %q", err, output.String())
	}
	// There is only an edge build, and the default is latest.
	if err := program.updateFrom(t.Context(), "", installed, machine.home); err == nil || !strings.Contains(err.Error(), "no version yet") {
		t.Errorf("error %v", err)
	}
	check(t, program.updateFrom(t.Context(), "edge", installed, machine.home))
	machine.want(output.String(), "edge from the edge channel", "new program: install")
	machine.wantFile(program.home.ConfigPath(), "channel: edge")
	machine.wantFile(program.home.ConfigPath(), "database: vault.kdbx")
	machine.unpack(trayProgram, script)
	machine.unpack(helperProgram, script)
	machine.install(machine.unpacked)
	output.Reset()
	// The next update stays on the channel.
	check(t, program.updateFrom(t.Context(), "", installed, machine.home))
	if text := output.String(); !strings.Contains(text, "already have") || strings.Contains(text, "new program") {
		t.Errorf("output %q", text)
	}
	program.web = handlerTransport{http.NotFoundHandler()}
	if err := program.updateFrom(t.Context(), "", installed, machine.home); err == nil || !strings.Contains(err.Error(), "nothing is installed") {
		t.Errorf("error %v", err)
	}
	machine.wantFile(installed, script)
}

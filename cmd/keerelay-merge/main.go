// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Command keerelay-merge does a three-way merge of KeePass databases.
//
// Exit status: 0 for success, 1 for an error, 2 for unresolved conflicts.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/adapter/kdbxfile"
	"github.com/403-html/keerelay/adapter/reportfile"
	"github.com/403-html/keerelay/app"
	"github.com/403-html/keerelay/core/merge"
)

// resolutions is a flag that collects uuid=local|remote values.
type resolutions map[string]merge.Choice

func (resolutions resolutions) String() string {
	return fmt.Sprint(map[string]merge.Choice(resolutions))
}

func (resolutions resolutions) Set(value string) error {
	uuidText, choice, ok := strings.Cut(value, "=")
	if !ok {
		return errors.New("want uuid=local or uuid=remote")
	}
	resolutions[strings.ToLower(uuidText)] = merge.Choice(choice)
	return nil
}

// Exit codes of keerelay-merge.
const (
	exitOK        = 0
	exitError     = 1
	exitConflicts = 2
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	flags := flag.NewFlagSet("keerelay-merge", flag.ContinueOnError)
	var paths app.Paths
	flags.StringVar(&paths.Base, "base", "", "common ancestor database")
	flags.StringVar(&paths.Local, "local", "", "local database, for example home.kdbx")
	flags.StringVar(&paths.Remote, "remote", "", "remote database, for example travel.kdbx")
	flags.StringVar(&paths.Out, "out", "merged.kdbx", "merged database to write")
	flags.StringVar(&paths.Report, "report", "merge-report.json", "report to write")
	keyFile := flags.String("keyfile", "", "key file (optional)")
	pwEnv := flags.String("password-env", "KEERELAY_PASSWORD", "env var with the password")
	res := resolutions{}
	flags.Var(res, "resolve", "conflict choice uuid=local|remote, or meta=...")
	if err := flags.Parse(args); err != nil {
		return exitError
	}
	if paths.Base == "" || paths.Local == "" || paths.Remote == "" {
		fmt.Fprintln(os.Stderr, "keerelay-merge: -base, -local and -remote are required")
		return exitError
	}
	creds, err := credentials(os.Getenv(*pwEnv), *keyFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "keerelay-merge:", err)
		return exitError
	}
	opts := merge.Options{Resolutions: res, Labels: merge.Labels{
		Base: label(paths.Base), Local: label(paths.Local), Remote: label(paths.Remote),
	}}
	service := app.Service{
		Vaults:  kdbxfile.Store{Credentials: creds},
		Reports: reportfile.Store{},
	}
	rep, err := service.MergeFiles(paths, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "keerelay-merge:", err)
		return exitError
	}
	summary := rep.Summary
	fmt.Printf("added %d, modified %d, deleted %d, moved %d, conflicts %d (unresolved %d)\n",
		summary.Added, summary.Modified, summary.Deleted, summary.Moved, summary.Conflicts, summary.Unresolved)
	if summary.Unresolved > 0 {
		return exitConflicts
	}
	return exitOK
}

func label(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func credentials(password, keyFile string) (*gkp.DBCredentials, error) {
	switch {
	case keyFile != "" && password != "":
		return gkp.NewPasswordAndKeyCredentials(password, keyFile)
	case keyFile != "":
		return gkp.NewKeyCredentials(keyFile)
	case password != "":
		return gkp.NewPasswordCredentials(password), nil
	}
	return nil, errors.New("no password and no key file")
}

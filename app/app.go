// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

// Package app runs the KeeRelay use cases. It reaches files and other
// systems only through the ports in this package.
package app

import (
	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/merge"
)

// Vaults is the port for database storage.
type Vaults interface {
	Open(path string) (*gkp.Database, error)
	Save(db *gkp.Database, path string, inputs ...string) error
	CheckOutput(out string, inputs ...string) error
}

// Reports is the port for merge report storage.
type Reports interface {
	Save(report merge.Report, path string, inputs ...string) error
	CheckOutput(out string, inputs ...string) error
}

// Paths are the file paths for MergeFiles.
type Paths struct {
	Base, Local, Remote string
	Out, Report         string
}

// Service runs the use cases with the adapters that it holds.
type Service struct {
	Vaults  Vaults
	Reports Reports
}

// MergeFiles merges three databases and saves the merged database and
// the report. It reads the inputs only.
func (service Service) MergeFiles(paths Paths, opts merge.Options) (*merge.Report, error) {
	inputs := []string{paths.Base, paths.Local, paths.Remote}
	if err := service.checkOutputs(paths, inputs); err != nil {
		return nil, err
	}
	var base, local, remote *gkp.Database
	err := service.open([]opening{
		{paths.Base, &base}, {paths.Local, &local}, {paths.Remote, &remote},
	})
	if err != nil {
		return nil, err
	}
	res, err := merge.Merge(base, local, remote, opts)
	if err != nil {
		return nil, err
	}
	if err := service.Vaults.Save(res.Database, paths.Out, inputs...); err != nil {
		return nil, err
	}
	report := merge.NewReport(res.Plan, opts.Labels)
	err = service.Reports.Save(report, paths.Report, inputs...)
	return &report, err
}

// opening is one database file to open and the variable for it.
type opening struct {
	path   string
	target **gkp.Database
}

func (service Service) open(openings []opening) error {
	for _, item := range openings {
		db, err := service.Vaults.Open(item.path)
		if err != nil {
			return err
		}
		*item.target = db
	}
	return nil
}

// checkOutputs refuses an output that is an input, before any write.
func (service Service) checkOutputs(paths Paths, inputs []string) error {
	if err := service.Vaults.CheckOutput(paths.Out, inputs...); err != nil {
		return err
	}
	// The report must not replace the merged database.
	return service.Reports.CheckOutput(paths.Report, append(inputs, paths.Out)...)
}

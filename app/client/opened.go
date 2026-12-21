// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package client

import (
	gkp "github.com/tobischo/gokeepasslib/v3"

	"github.com/403-html/keerelay/core/vault"
)

// opened keeps the decrypted databases of one sync by their digest. The
// key derivation is slow on purpose, so each file needs it only once.
type opened struct {
	databases Databases
	known     map[string]*gkp.Database
}

func newOpened(databases Databases) opened {
	return opened{databases: databases, known: map[string]*gkp.Database{}}
}

// open decrypts a database. The caller must not change the result.
func (cache opened) open(label string, data []byte) (*gkp.Database, error) {
	sum := vault.Sum(data)
	if db, ok := cache.known[sum]; ok {
		return db, nil
	}
	db, err := cache.databases.Open(label, data)
	if err != nil {
		return nil, err
	}
	cache.known[sum] = db
	return db, nil
}

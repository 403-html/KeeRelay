// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel = windows.NewLazySystemDLL("kernel32.dll")
	// processList and freeConsole are functions of the console.
	processList = kernel.NewProc("GetConsoleProcessList")
	freeConsole = kernel.NewProc("FreeConsole")
)

// detachConsole closes the console window of the tray, if Windows made it
// only for this process. The console of a terminal stays.
func detachConsole() {
	if ownConsole() {
		_, _, _ = freeConsole.Call()
	}
}

// fromDesktop reports if Explorer started the program. Then the console
// has no other process, for example no terminal.
func fromDesktop() bool { return ownConsole() }

func ownConsole() bool {
	var list [2]uint32
	count, _, _ := processList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)))
	return count == 1
}

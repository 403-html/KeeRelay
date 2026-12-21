// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

// Package gtkui shows the dialogs of the tray client in one GTK window
// with libadwaita. It loads the libraries at the start of the program, so
// only the helper program uses it. The tray client never does.
package gtkui

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"codeberg.org/puregotk/puregotk/v4/adw"
	"codeberg.org/puregotk/puregotk/v4/gio"
	"codeberg.org/puregotk/puregotk/v4/glib"
	"codeberg.org/puregotk/puregotk/v4/gobject"
	"codeberg.org/puregotk/puregotk/v4/gtk"

	"github.com/403-html/keerelay/adapter/uihelper"
)

// Oldest versions of the libraries, for the widgets of the pages.
const (
	gtkMinor = 10
	adwMinor = 4
	appID    = "keerelay.Dialogs"
)

// Size of the window, in pixels.
const (
	windowWidth  = 520
	windowHeight = 560
)

// ErrOld means that GTK or libadwaita is too old for the pages.
var ErrOld = errors.New("GTK 4.10 and libadwaita 1.4 or newer are necessary")

// session is the window and the state of its page. Only the GTK thread uses
// it, except for the requests channel.
type session struct {
	app      *adw.Application
	window   *adw.ApplicationWindow
	output   *json.Encoder
	requests chan *uihelper.Request

	// pending is true while the tray client waits for an answer.
	pending bool
	// closed is true after the user closed the window.
	closed bool
	page   page

	// GTK keeps one callback for each function pointer, and there is a
	// limit. So each signal has one handler for all widgets.
	onActivate func(gio.Application)
	onIdle     glib.SourceFunc
	onClick    func(gtk.Button)
	onEnter    func(adw.EntryRow)
	onNotify   func(gobject.Object, uintptr)
	onRow      func(gtk.ListBox, uintptr)
	onClose    func(gtk.Window) bool
	onFile     gio.AsyncReadyCallback
}

// Serve shows the dialogs of the requests in the input, until the input
// ends. It returns the exit code of the program.
func Serve(input io.Reader, output io.Writer) (int, error) {
	if gtk.GetMajorVersion() != 4 || gtk.GetMinorVersion() < gtkMinor ||
		adw.GetMajorVersion() != 1 || adw.GetMinorVersion() < adwMinor {
		return 1, ErrOld
	}
	shown := &session{output: json.NewEncoder(output), requests: make(chan *uihelper.Request, 1)}
	shown.app = adw.NewApplication(appID, gio.GApplicationNonUniqueValue)
	shown.handlers()
	shown.app.ConnectActivate(&shown.onActivate)
	go shown.read(json.NewDecoder(input))
	return int(shown.app.Run(int32(len(os.Args[:1])), os.Args[:1])), nil
}

func (shown *session) handlers() {
	shown.onActivate = func(gio.Application) { shown.start() }
	shown.onIdle = func(uintptr) bool { shown.next(); return false }
	shown.onClick = func(button gtk.Button) { shown.page.click(button.GoPointer()) }
	shown.onEnter = func(adw.EntryRow) { shown.page.click(shown.page.primary) }
	shown.onNotify = func(gobject.Object, uintptr) {
		if shown.page.typed != nil {
			shown.page.typed()
		}
	}
	shown.onRow = func(_ gtk.ListBox, row uintptr) {
		shown.page.pickRow(int(gtk.ListBoxRowNewFromInternalPtr(row).GetIndex()))
	}
	shown.onClose = func(gtk.Window) bool { shown.close(); return false }
	shown.onFile = func(_, result, _ uintptr) { shown.page.fileDone(&gio.AsyncResultBase{Ptr: result}) }
}

// start makes the window. It shows the window with the first page.
func (shown *session) start() {
	// The program ends at the end of the input, not with the window.
	shown.app.Hold()
	loadStyle()
	shown.window = adw.NewApplicationWindow(&shown.app.Application)
	shown.window.SetTitle("KeeRelay")
	shown.window.SetDefaultSize(windowWidth, windowHeight)
	shown.window.SetHideOnClose(true)
	shown.window.ConnectCloseRequest(&shown.onClose)
	_ = shown.output.Encode(uihelper.Answer{Ready: true, Version: uihelper.Version})
}

// read sends each request to the GTK thread. nil is the end of the input.
func (shown *session) read(input *json.Decoder) {
	for {
		var request uihelper.Request
		if err := input.Decode(&request); err != nil {
			shown.requests <- nil
			glib.IdleAdd(&shown.onIdle, 0)
			return
		}
		shown.requests <- &request
		glib.IdleAdd(&shown.onIdle, 0)
	}
}

// next shows the page of the next request.
func (shown *session) next() {
	request := <-shown.requests
	if request == nil {
		shown.window.Destroy()
		shown.app.Release()
		shown.app.Quit()
		return
	}
	shown.pending = true
	if shown.closed {
		shown.answer(uihelper.Answer{Cancelled: true, Closed: true})
		return
	}
	shown.page = page{owner: shown, actions: map[uintptr]func(){}}
	shown.window.SetContent(shown.page.build(request))
	shown.window.Present()
	shown.page.focus()
}

// answer sends the answer. The page stays, but it waits for the tray
// client, until the next request.
func (shown *session) answer(answer uihelper.Answer) {
	if !shown.pending {
		return
	}
	shown.pending = false
	shown.page.wait()
	_ = shown.output.Encode(answer)
}

// close hides the window. The answer to each request after it is Closed.
func (shown *session) close() {
	shown.closed = true
	shown.answer(uihelper.Answer{Cancelled: true, Closed: true})
}

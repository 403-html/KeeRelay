// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package gtkui

import (
	"cmp"

	"codeberg.org/puregotk/puregotk/v4/adw"
	"codeberg.org/puregotk/puregotk/v4/gio"
	"codeberg.org/puregotk/puregotk/v4/gtk"

	"github.com/403-html/keerelay/adapter/uihelper"
	"github.com/403-html/keerelay/core/setup"
	"github.com/403-html/keerelay/core/tray"
)

// newFile is the name that the dialog suggests for a new database.
const newFile = "vault.kdbx"

func (shown *page) ask(question *tray.Question) *gtk.Widget {
	style, icon := suggested, "dialog-question-symbolic"
	if question.Danger {
		style, icon = destructive, "user-trash-symbolic"
	}
	body := centered(icon)
	body.Append(&middle(question.Text).Widget)
	var buttons []*gtk.Button
	if question.Cancel != "" {
		cancel := shown.button(question.Cancel, "", shown.cancel)
		buttons = append(buttons, cancel)
		// A stray Enter key must not remove something.
		if question.Danger {
			shown.focused = &cancel.Widget
		}
	}
	if question.Second != "" {
		buttons = append(buttons, shown.button(question.Second, "", func() { shown.send(uihelper.Answer{}) }))
	}
	first := shown.button(question.First, style, func() { shown.send(uihelper.Answer{First: true}) })
	return shown.frame(question.Title, body, append(buttons, first)...)
}

func (shown *page) secret(prompt *tray.Prompt) *gtk.Widget {
	body := centered("dialog-password-symbolic")
	body.Append(&middle(prompt.Text).Widget)
	problem(body, prompt)
	password := adw.NewPasswordEntryRow()
	password.SetUseMarkup(false)
	password.SetTitle("Password")
	password.ConnectEntryActivated(&shown.owner.onEnter)
	fields := list()
	fields.Append(&password.Widget)
	body.Append(&fields.Widget)
	shown.focused = &password.Widget
	send := shown.button(cmp.Or(prompt.Button, "Continue"), suggested, func() {
		shown.send(uihelper.Answer{Text: password.GetText()})
	})
	return shown.frame(prompt.Title, body, shown.button("Cancel", "", shown.cancel), send)
}

func (shown *page) connect(prompt *tray.Prompt) *gtk.Widget {
	body := centered("network-server-symbolic")
	body.Append(&middle(prompt.Text).Widget)
	problem(body, prompt)
	server := adw.NewEntryRow()
	server.SetUseMarkup(false)
	server.SetTitle("Setup string or server address")
	server.SetInputPurpose(gtk.InputPurposeUrlValue)
	server.ConnectEntryActivated(&shown.owner.onEnter)
	server.ConnectNotify(&shown.owner.onNotify)
	code := adw.NewPasswordEntryRow()
	code.SetUseMarkup(false)
	code.SetTitle("Code, for example 123-456")
	code.ConnectEntryActivated(&shown.owner.onEnter)
	fields := list()
	fields.Append(&server.Widget)
	fields.Append(&code.Widget)
	body.Append(&fields.Widget)
	found := middle("", dimmed)
	found.SetVisible(false)
	body.Append(&found.Widget)
	shown.typed = func() { showSetup(server.GetText(), &code.Widget, found) }
	shown.focused = &server.Widget
	send := shown.button(cmp.Or(prompt.Button, "Connect"), suggested, func() {
		shown.send(uihelper.Answer{Connection: tray.Connection{Server: server.GetText(), Code: code.GetText()}})
	})
	return shown.frame(prompt.Title, body, shown.button("Cancel", "", shown.cancel), send)
}

// showSetup turns off the code if the text is a setup string, and shows
// the server of the string.
func showSetup(text string, code *gtk.Widget, found *gtk.Label) {
	typed, ok := setup.Parse(text)
	code.SetSensitive(!ok)
	found.SetVisible(ok)
	if !ok {
		return
	}
	note := "Setup string for " + typed.Server + "."
	if typed.Hash != "" {
		note += " The device checks the certificate before it sends the code."
	}
	found.SetText(note)
}

// file opens the file dialog of GTK over the window.
func (shown *page) file(title string, create bool) *gtk.Widget {
	body := centered("document-open-symbolic")
	body.Append(&middle("Select the file in the file dialog.", dimmed).Widget)
	chooser := gtk.NewFileDialog()
	chooser.SetTitle(title)
	chooser.SetModal(true)
	finish := chooser.OpenFinish
	if create {
		chooser.SetInitialName(newFile)
		finish = chooser.SaveFinish
	}
	shown.chooser = func() {
		start := chooser.Open
		if create {
			start = chooser.Save
		}
		start(&shown.owner.window.Window, gio.NewCancellable(), &shown.owner.onFile, 0)
	}
	shown.opened = func(result gio.AsyncResult) {
		picked, err := finish(result)
		if err != nil || picked == nil || picked.GetPath() == "" {
			shown.cancel()
			return
		}
		shown.send(uihelper.Answer{Text: picked.GetPath()})
	}
	return shown.frame(title, body, shown.button("Cancel", "", shown.cancel))
}

// pick shows a row for each line. A click on a row selects it.
func (shown *page) pick(choices *tray.List) *gtk.Widget {
	body := column(wideSpace)
	body.Append(&label(choices.Text).Widget)
	rows := list()
	for _, line := range choices.Rows {
		item := row(line.Title, line.Detail)
		item.SetActivatable(true)
		item.AddSuffix(&gtk.NewImageFromIconName("go-next-symbolic").Widget)
		rows.Append(&item.Widget)
	}
	rows.ConnectRowActivated(&shown.owner.onRow)
	body.Append(&rows.Widget)
	shown.rows = func(index int) { shown.send(uihelper.Answer{Index: index}) }
	return shown.frame(choices.Title, body, shown.button("Close", "", shown.cancel))
}

func (shown *page) show(title, text string) *gtk.Widget {
	body := centered("dialog-information-symbolic")
	shownText := middle(text)
	shownText.SetSelectable(true)
	body.Append(&shownText.Widget)
	return shown.frame(title, body, shown.button("Close", suggested, shown.closed))
}

func (shown *page) fail(text string) *gtk.Widget {
	body := centered("dialog-warning-symbolic")
	body.Append(&middle("The task did not complete", titleText).Widget)
	detail := middle(text)
	detail.SetSelectable(true)
	body.Append(&detail.Widget)
	return shown.frame("Problem", body, shown.button("Close", suggested, shown.closed))
}

// facts shows a row for each fact, and copies all of them as text.
func (shown *page) facts(title string, facts []tray.Fact) *gtk.Widget {
	body := column(space)
	rows := list()
	for _, fact := range facts {
		item := row(fact.Name, fact.Value)
		item.SetSubtitleSelectable(true)
		rows.Append(&item.Widget)
	}
	body.Append(&rows.Widget)
	copyAll := shown.button("Copy", "", func() {
		body.GetClipboard().SetText(tray.FactsText(facts))
		shown.toasts.AddToast(adw.NewToast("Copied"))
	})
	return shown.frame(title, body, copyAll, shown.button("Close", suggested, shown.closed))
}

// closed is the answer of a button that only closes a text.
func (shown *page) closed() { shown.send(uihelper.Answer{}) }

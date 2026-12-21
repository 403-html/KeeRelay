// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package gtkui

import (
	"codeberg.org/puregotk/puregotk/v4/gtk"

	"github.com/403-html/keerelay/adapter/uihelper"
	"github.com/403-html/keerelay/core/tray"
)

// iconSize is the size of a large icon, in pixels.
const iconSize = 64

// Columns of the table of fields.
const (
	nameColumn = iota
	localColumn
	remoteColumn
)

// Names of the two sides.
const (
	localName  = "This device"
	remoteName = "Server"
)

// choose shows both versions of a conflict and the fields side by side.
func (shown *page) choose(conflict *tray.Conflict) *gtk.Widget {
	body := column(wideSpace)
	top := column(smallSpace)
	name := conflict.Name
	if conflict.HiddenName {
		name = "An entry with a protected title"
	}
	top.Append(&label(name, titleText).Widget)
	top.Append(&label(conflict.Kind, dimmed).Widget)
	body.Append(&top.Widget)
	sides := list()
	sides.Append(&row(localName, sideText(conflict.Local)).Widget)
	sides.Append(&row(remoteName, sideText(conflict.Remote)).Widget)
	body.Append(&sides.Widget)
	if len(conflict.Fields) > 0 {
		body.Append(&fields(conflict.Fields).Widget)
	}
	body.Append(&label(conflict.Note, dimmed).Widget)
	// A stray Enter key must not select a version.
	later := shown.button(tray.Later, "", shown.cancel)
	shown.focused = &later.Widget
	return shown.frame(conflict.Title, body, later,
		shown.button(tray.KeepRemote, "", func() { shown.send(uihelper.Answer{}) }),
		shown.button(tray.KeepLocal, "", func() { shown.send(uihelper.Answer{First: true}) }),
	)
}

// fields is a table in a card: the name, this device and the server.
func fields(changes []tray.Change) *gtk.Box {
	table := gtk.NewGrid()
	table.SetRowSpacing(space)
	table.SetColumnSpacing(wideSpace)
	for index, side := range []string{"Field", localName, remoteName} {
		table.Attach(&label(side, heading).Widget, int32(index), 0, 1, 1)
	}
	for i, change := range changes {
		line := int32(i + 1)
		table.Attach(&label(change.Name, dimmed).Widget, nameColumn, line, 1, 1)
		table.Attach(&value(change.Local).Widget, localColumn, line, 1, 1)
		table.Attach(&value(change.Remote).Widget, remoteColumn, line, 1, 1)
	}
	table.SetMarginTop(space)
	table.SetMarginBottom(space)
	table.SetMarginStart(space)
	table.SetMarginEnd(space)
	box := column(0)
	box.AddCssClass(card)
	box.Append(&table.Widget)
	return box
}

// sideText tells when the version changed and where it is.
func sideText(side tray.Side) string {
	switch {
	case side.Deleted:
		return "Deleted"
	case side.Modified == "":
		return "In the group " + side.Group
	}
	return "Modified " + side.Modified + " · in the group " + side.Group
}

// value shows a value of a field. A hidden value has no text.
func value(cell tray.Cell) *gtk.Label {
	switch {
	case cell.Missing:
		return label("Not set", dimmed)
	case cell.Hidden:
		return label("Hidden", dimmed)
	}
	shown := label(cell.Text)
	shown.SetSelectable(true)
	shown.SetHexpand(true)
	return shown
}

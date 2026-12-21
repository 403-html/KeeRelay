// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

//go:build linux

package gtkui

import (
	"codeberg.org/puregotk/puregotk/v4/adw"
	"codeberg.org/puregotk/puregotk/v4/gio"
	"codeberg.org/puregotk/puregotk/v4/gtk"

	"github.com/403-html/keerelay/adapter/uihelper"
	"github.com/403-html/keerelay/core/tray"
)

// Spaces of the layout, in pixels.
const (
	space      = 12
	smallSpace = 6
	wideSpace  = 18
	pageMargin = 24
	maxWidth   = 480
	center     = 0.5
)

// Style classes of libadwaita.
const (
	suggested   = "suggested-action"
	destructive = "destructive-action"
	boxedList   = "boxed-list"
	dimmed      = "dim-label"
	errorText   = "error"
	heading     = "heading"
	titleText   = "title-2"
	card        = "card"
)

// page is the content of the window for one request.
type page struct {
	owner *session
	// actions has the action of each button, by its pointer.
	actions map[uintptr]func()
	// primary is the button for the Enter key.
	primary uintptr
	// focused gets the focus when the page shows.
	focused *gtk.Widget
	// rows answers a click on a row of the list. chooser is a file dialog.
	rows func(index int)
	// typed reads a field again after each change of a text.
	typed   func()
	chooser func()
	opened  func(result gio.AsyncResult)

	body    *gtk.Box
	bar     *gtk.Box
	spinner *gtk.Spinner
	toasts  *adw.ToastOverlay
}

func (shown *page) build(request *uihelper.Request) *gtk.Widget {
	switch request.Kind {
	case uihelper.Ask:
		return shown.ask(request.Question)
	case uihelper.Connect:
		return shown.connect(request.Prompt)
	case uihelper.Secret:
		return shown.secret(request.Prompt)
	case uihelper.File:
		return shown.file(request.Title, request.Create)
	case uihelper.Pick:
		return shown.pick(request.List)
	case uihelper.Choose:
		return shown.choose(request.Conflict)
	case uihelper.Facts:
		return shown.facts(request.Title, request.Facts)
	case uihelper.Fail:
		return shown.fail(request.Text)
	}
	return shown.show(request.Title, request.Text)
}

func (shown *page) click(button uintptr) {
	if action, ok := shown.actions[button]; ok {
		action()
	}
}

func (shown *page) pickRow(index int) {
	if shown.rows != nil {
		shown.rows(index)
	}
}

func (shown *page) fileDone(result gio.AsyncResult) {
	if shown.opened != nil {
		shown.opened(result)
	}
}

// focus runs after the window shows the page.
func (shown *page) focus() {
	if shown.focused != nil {
		shown.focused.GrabFocus()
	}
	if shown.chooser != nil {
		shown.chooser()
	}
}

// wait shows that the tray client works. The user cannot click.
func (shown *page) wait() {
	shown.body.SetSensitive(false)
	shown.bar.SetSensitive(false)
	shown.spinner.SetVisible(true)
	shown.spinner.Start()
}

func (shown *page) send(answer uihelper.Answer) { shown.owner.answer(answer) }

func (shown *page) cancel() { shown.send(uihelper.Answer{Cancelled: true}) }

// frame puts the body between the header and the buttons. The last button
// is the primary one.
func (shown *page) frame(title string, body *gtk.Box, buttons ...*gtk.Button) *gtk.Widget {
	toolbar, header := adw.NewToolbarView(), adw.NewHeaderBar()
	header.SetTitleWidget(&adw.NewWindowTitle(title, "KeeRelay").Widget)
	shown.spinner = gtk.NewSpinner()
	shown.spinner.SetVisible(false)
	header.PackEnd(&shown.spinner.Widget)
	toolbar.AddTopBar(&header.Widget)

	body.SetMarginTop(pageMargin)
	body.SetMarginBottom(pageMargin)
	body.SetMarginStart(pageMargin)
	body.SetMarginEnd(pageMargin)
	clamp := adw.NewClamp()
	clamp.SetMaximumSize(maxWidth)
	clamp.SetChild(&body.Widget)
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNeverValue, gtk.PolicyAutomaticValue)
	scroll.SetVexpand(true)
	scroll.SetChild(&clamp.Widget)
	shown.toasts = adw.NewToastOverlay()
	shown.toasts.SetChild(&scroll.Widget)
	toolbar.SetContent(&shown.toasts.Widget)

	shown.bar = gtk.NewBox(gtk.OrientationHorizontalValue, space)
	shown.bar.SetHalign(gtk.AlignEndValue)
	shown.bar.SetMarginTop(space)
	shown.bar.SetMarginBottom(space)
	shown.bar.SetMarginStart(space)
	shown.bar.SetMarginEnd(space)
	for _, button := range buttons {
		shown.bar.Append(&button.Widget)
	}
	if len(buttons) > 0 {
		last := buttons[len(buttons)-1]
		shown.primary = last.GoPointer()
		if shown.focused == nil {
			shown.focused = &last.Widget
		}
	}
	toolbar.AddBottomBar(&shown.bar.Widget)
	shown.body = body
	return &toolbar.Widget
}

// button makes a button with an action. style can be empty.
func (shown *page) button(text, style string, action func()) *gtk.Button {
	made := gtk.NewButtonWithLabel(text)
	if style != "" {
		made.AddCssClass(style)
	}
	made.ConnectClicked(&shown.owner.onClick)
	shown.actions[made.GoPointer()] = action
	return made
}

// column is a vertical box for the body.
func column(spacing int32) *gtk.Box { return gtk.NewBox(gtk.OrientationVerticalValue, spacing) }

// centered is a body for a short page. It has a large icon above the
// text, in the middle of the window.
func centered(icon string) *gtk.Box {
	body := column(wideSpace)
	body.SetValign(gtk.AlignCenterValue)
	body.SetVexpand(true)
	image := gtk.NewImageFromIconName(icon)
	image.SetPixelSize(iconSize)
	image.AddCssClass(pageIcon)
	body.Append(&image.Widget)
	return body
}

// middle shows a text in the middle of a centered body.
func middle(text string, classes ...string) *gtk.Label {
	made := label(text, classes...)
	made.SetXalign(center)
	made.SetJustify(gtk.JustifyCenterValue)
	return made
}

// label shows a plain text. GTK does not read it as markup.
func label(text string, classes ...string) *gtk.Label {
	made := gtk.NewLabel(text)
	made.SetWrap(true)
	made.SetXalign(0)
	for _, class := range classes {
		made.AddCssClass(class)
	}
	return made
}

// list is a box of rows with the style of libadwaita.
func list() *gtk.ListBox {
	made := gtk.NewListBox()
	made.SetSelectionMode(gtk.SelectionNoneValue)
	made.AddCssClass(boxedList)
	return made
}

// row shows a title and a subtitle as plain text, never as markup.
func row(title, subtitle string) *adw.ActionRow {
	made := adw.NewActionRow()
	made.SetUseMarkup(false)
	made.SetTitle(title)
	made.SetSubtitle(subtitle)
	return made
}

// problem shows why the last answer failed, or nothing.
func problem(body *gtk.Box, prompt *tray.Prompt) {
	if prompt.Problem != "" {
		body.Append(&middle(prompt.Problem, errorText).Widget)
	}
}

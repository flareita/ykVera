// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

var modalStyle = co.WS_CAPTION | co.WS_BORDER | co.WS_CLIPCHILDREN | co.WS_VISIBLE

func closeModal(modal *ui.Modal) {
	_ = modal.Hwnd().PostMessage(co.WM_CLOSE, 0, 0)
}

// comboBoxes sizes the drop-down lists of a dialog. windigo creates combo
// boxes with a zero height, which leaves no room for the list: the closed
// field shows the selected item, but opening it shows nothing. onCreated,
// called once the controls exist, gives each box the height of its items plus
// the closed field.
type comboBoxes struct {
	items []comboBoxItem
}

type comboBoxItem struct {
	ctrl  *ui.ComboBox
	width int
}

// add registers a combo box with the pixel width it was created with (the
// value passed to ui.DpiX).
func (c *comboBoxes) add(ctrl *ui.ComboBox, width int) *ui.ComboBox {
	c.items = append(c.items, comboBoxItem{ctrl: ctrl, width: width})
	return ctrl
}

func (c *comboBoxes) onCreated() {
	for _, item := range c.items {
		h := item.ctrl.Hwnd()
		if h == 0 {
			continue
		}
		rows := item.ctrl.ItemCount() + 1 // one row for the closed field
		_ = h.SetWindowPos(win.HWND(0), win.POINT{},
			win.SIZE{Cx: int32(item.width), Cy: int32(ui.DpiY(26 * rows))},
			co.SWP_NOZORDER|co.SWP_NOMOVE)
	}
}

// openMount shows the Mount dialog, with the volume path preset when initial
// is not empty.
func (a *app) openMount(initial string) {
	s := a.theme.newSkin(colorWindow)
	var combos comboBoxes
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("Mount volume").
			Size(ui.Dpi(540, 340)).
			Style(modalStyle),
	)

	s.label(modal, "Mount volume", 20, 12, 400, 30, a.theme.fonts.sheet, colorText, colorWindow, co.SS_LEFT)
	ui.NewStatic(modal, ui.OptsStatic().Text("File").Position(ui.Dpi(20, 55)))
	path := ui.NewEdit(modal,
		ui.OptsEdit().Text(initial).Position(ui.Dpi(80, 53)).Width(ui.DpiX(350)))
	choose := s.button(modal, buttonPlain, "Choose...", 440, 51, 80, 26, colorWindow)

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 90)))
	slot := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 88)).Width(ui.DpiX(110))),
		ui.DpiX(110))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(260, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(300, 88)).Width(ui.DpiX(100)))

	phraseLabel := ui.NewStatic(modal, ui.OptsStatic().Text("Passphrase (optional)").Position(ui.Dpi(20, 125)))
	phrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 123)).Width(ui.DpiX(296)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	hidePhrase := revealButton(s, modal, phrase, 464, 122)

	readonly := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Read-only").Position(ui.Dpi(20, 158)))
	// Off every time the dialog opens: the dialog is built anew each time.
	noYubiKey := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Use VeraCrypt password (no YubiKey)").Position(ui.Dpi(130, 158)))

	status := newReadOnlyBox(modal, 20, 190, 500, 60, true)
	s.text(status, a.theme.fonts.body, colorText, colorCard)

	cancel := s.button(modal, buttonPlain, "Cancel", 330, 272, 90, 30, colorWindow)
	mount := s.button(modal, buttonPrimary, "Mount", 430, 272, 90, 30, colorWindow)

	choose.On().BnClicked(func() {
		if selected, err := openFileDialog(modal.Hwnd(), "Choose a VeraCrypt volume"); err != nil {
			status.SetText(err.Error())
		} else if selected != "" {
			path.SetText(selected)
		}
	})
	noYubiKey.On().BnClicked(func() {
		// The field holds either the YubiKey passphrase or the whole
		// VeraCrypt password: never carry one over as the other.
		phrase.SetText("")
		hidePhrase()
		plain := noYubiKey.IsChecked()
		slot.Hwnd().EnableWindow(!plain)
		if plain {
			phraseLabel.SetTextAndResize("VeraCrypt password")
		} else {
			phraseLabel.SetTextAndResize("Passphrase (optional)")
		}
	})
	cancel.On().BnClicked(func() { closeModal(modal) })
	mount.On().BnClicked(func() {
		slotNo := slot.SelectedIndex() + 1
		a.mountAction(modal, status, cancel, mount,
			path.Text(), slotNo, pim.Text(), phrase.Text(), readonly.IsChecked(), noYubiKey.IsChecked())
	})

	s.attach(modal, combos.onCreated)
	modal.ShowModal()
}

func (a *app) openCreate() {
	s := a.theme.newSkin(colorWindow)
	var combos comboBoxes
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("Create volume").
			Size(ui.Dpi(620, 470)).
			Style(modalStyle),
	)

	s.label(modal, "Create volume", 20, 12, 400, 30, a.theme.fonts.sheet, colorText, colorWindow, co.SS_LEFT)
	ui.NewStatic(modal, ui.OptsStatic().Text("File").Position(ui.Dpi(20, 55)))
	path := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(80, 53)).Width(ui.DpiX(430)))
	choose := s.button(modal, buttonPlain, "Choose...", 520, 51, 80, 26, colorWindow)
	if home, err := os.UserHomeDir(); err == nil {
		path.SetText(filepath.Join(home, "vault.hc"))
	}

	ui.NewStatic(modal, ui.OptsStatic().Text("Size").Position(ui.Dpi(20, 90)))
	size := ui.NewEdit(modal,
		ui.OptsEdit().Text("500").Position(ui.Dpi(70, 88)).Width(ui.DpiX(80)))
	unit := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("MB", "GB").Select(0).Position(ui.Dpi(160, 88)).Width(ui.DpiX(70))),
		ui.DpiX(70))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(250, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(290, 88)).Width(ui.DpiX(80)))

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 125)))
	slot := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 123)).Width(ui.DpiX(110))),
		ui.DpiX(110))
	ui.NewStatic(modal, ui.OptsStatic().Text("Filesystem").Position(ui.Dpi(260, 125)))
	fs := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("exFAT", "NTFS").Select(0).Position(ui.Dpi(340, 123)).Width(ui.DpiX(100))),
		ui.DpiX(100))

	ui.NewStatic(modal, ui.OptsStatic().Text("Cipher").Position(ui.Dpi(20, 160)))
	cipher := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("AES", "Serpent", "Twofish").Select(0).Position(ui.Dpi(90, 158)).Width(ui.DpiX(100))),
		ui.DpiX(100))
	ui.NewStatic(modal, ui.OptsStatic().Text("Label").Position(ui.Dpi(210, 160)))
	label := ui.NewEdit(modal,
		ui.OptsEdit().Text("YKVERA").Position(ui.Dpi(260, 158)).Width(ui.DpiX(260)))

	quick := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Quick format (skip encrypted-zero fill)").Position(ui.Dpi(20, 193)))
	noFormat := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Container only (no filesystem)").Position(ui.Dpi(20, 218)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Passphrase (optional)").Position(ui.Dpi(20, 250)))
	phrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 248)).Width(ui.DpiX(376)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	revealButton(s, modal, phrase, 544, 247)
	ui.NewStatic(modal, ui.OptsStatic().Text("Repeat passphrase").Position(ui.Dpi(20, 282)))
	confirm := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 280)).Width(ui.DpiX(376)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	revealButton(s, modal, confirm, 544, 279)

	status := newReadOnlyBox(modal, 20, 315, 580, 60, true)
	s.text(status, a.theme.fonts.body, colorText, colorCard)

	cancel := s.button(modal, buttonPlain, "Cancel", 420, 402, 90, 30, colorWindow)
	create := s.button(modal, buttonPrimary, "Create", 520, 402, 90, 30, colorWindow)

	choose.On().BnClicked(func() {
		if selected, err := saveFileDialog(modal.Hwnd(), "Create a VeraCrypt volume", "vault.hc"); err != nil {
			status.SetText(err.Error())
		} else if selected != "" {
			path.SetText(selected)
		}
	})
	cancel.On().BnClicked(func() { closeModal(modal) })
	create.On().BnClicked(func() {
		a.createAction(modal, status, cancel, create,
			path.Text(), size.Text(), unit.CurrentText(), pim.Text(),
			slot.SelectedIndex()+1, fs.CurrentText(), cipher.CurrentText(),
			label.Text(), quick.IsChecked(), noFormat.IsChecked(), phrase.Text(), confirm.Text())
	})

	s.attach(modal, combos.onCreated)
	modal.ShowModal()
}

func (a *app) openChangePassword() {
	s := a.theme.newSkin(colorWindow)
	var combos comboBoxes
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("Change password").
			Size(ui.Dpi(620, 540)).
			Style(modalStyle),
	)

	s.label(modal, "Change password", 20, 12, 400, 30, a.theme.fonts.sheet, colorText, colorWindow, co.SS_LEFT)
	ui.NewStatic(modal, ui.OptsStatic().Text("Volume file").Position(ui.Dpi(20, 55)))
	path := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(110, 53)).Width(ui.DpiX(400)))
	choose := s.button(modal, buttonPlain, "Choose...", 520, 51, 80, 26, colorWindow)

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 90)))
	slot := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 88)).Width(ui.DpiX(110))),
		ui.DpiX(110))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(260, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(300, 88)).Width(ui.DpiX(80)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Current access").Position(ui.Dpi(20, 125)))
	currentAccess := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts(accessYubiKey, accessPassword).Select(0).Position(ui.Dpi(220, 123)).Width(ui.DpiX(200))),
		ui.DpiX(200))
	currentLabel := ui.NewStatic(modal, ui.OptsStatic().Text("Current passphrase (if any)").Position(ui.Dpi(20, 160)))
	current := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(220, 158)).Width(ui.DpiX(316)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	hideCurrent := revealButton(s, modal, current, 544, 157)

	ui.NewStatic(modal, ui.OptsStatic().Text("New access").Position(ui.Dpi(20, 195)))
	newAccess := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts(accessYubiKey, accessPassword).Select(0).Position(ui.Dpi(220, 193)).Width(ui.DpiX(200))),
		ui.DpiX(200))
	ui.NewStatic(modal, ui.OptsStatic().Text("New passphrase").Position(ui.Dpi(20, 230)))
	mode := combos.add(ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Keep current", "Set new", "Remove").Select(0).Position(ui.Dpi(220, 228)).Width(ui.DpiX(200))),
		ui.DpiX(200))

	newLabel := ui.NewStatic(modal, ui.OptsStatic().Text("New passphrase").Position(ui.Dpi(20, 265)))
	newPhrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(220, 263)).Width(ui.DpiX(316)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	hideNewPhrase := revealButton(s, modal, newPhrase, 544, 262)
	confirmLabel := ui.NewStatic(modal, ui.OptsStatic().Text("Repeat new passphrase").Position(ui.Dpi(20, 300)))
	confirm := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(220, 298)).Width(ui.DpiX(316)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	hideConfirm := revealButton(s, modal, confirm, 544, 297)

	ui.NewStatic(modal, ui.OptsStatic().Text("New PIM (empty = keep)").Position(ui.Dpi(20, 335)))
	newPIM := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(220, 333)).Width(ui.DpiX(100)))

	status := newReadOnlyBox(modal, 20, 370, 580, 60, true)
	s.text(status, a.theme.fonts.body, colorText, colorCard)

	cancel := s.button(modal, buttonPlain, "Cancel", 420, 462, 90, 30, colorWindow)
	change := s.button(modal, buttonPrimary, "Change", 520, 462, 90, 30, colorWindow)

	// The slot is needed only while one side uses the YubiKey. A field never
	// keeps a passphrase when it becomes a VeraCrypt password, or vice versa.
	updateSlot := func() {
		slot.Hwnd().EnableWindow(currentAccess.SelectedIndex() == 0 || newAccess.SelectedIndex() == 0)
	}

	const adoptionHint = "Adopting a VeraCrypt password: the volume gets the YubiKey only. " +
		"Choose \"Set new\" to add a passphrase; a passphrase typed with \"None\" is ignored."

	// A volume adopted from a VeraCrypt password has no passphrase to keep or
	// remove, so it offers None (YubiKey only) or Set new. Without this, "Keep
	// current" looks like it keeps the passphrase in the field, but adoption
	// drops it.
	adopting := false
	setModeItems := func(adopt bool) {
		keepSetNew := mode.SelectedIndex() == 1
		mode.DeleteAllItems()
		if adopt {
			mode.AddItem("None (YubiKey only)", "Set new")
		} else {
			mode.AddItem("Keep current", "Set new", "Remove")
		}
		if keepSetNew {
			mode.SelectIndex(1)
		} else {
			mode.SelectIndex(0)
		}
		adopting = adopt
	}

	// The new passphrase fields are used only by a VeraCrypt password (New
	// access) or by Set new. Otherwise they are disabled and cleared, so a
	// typed passphrase cannot be mistaken for one that will be applied.
	syncFields := func() {
		plain := newAccess.SelectedIndex() == 1
		mode.Hwnd().EnableWindow(!plain)
		useFields := plain || mode.SelectedIndex() == 1
		newPhrase.Hwnd().EnableWindow(useFields)
		confirm.Hwnd().EnableWindow(useFields)
		if !useFields {
			newPhrase.SetText("")
			confirm.SetText("")
			hideNewPhrase()
			hideConfirm()
		}
		switch {
		case adopting && plain:
			status.SetText("Changes the VeraCrypt password. The YubiKey is not used.")
		case adopting:
			status.SetText(adoptionHint)
		case plain:
			status.SetText("Release: the volume will open with the VeraCrypt password alone, in ykVera or stock VeraCrypt.")
		default:
			status.SetText("The current passphrase is kept unless you choose Set new or Remove.")
		}
	}

	currentAccess.On().CbnSelChange(func() {
		current.SetText("")
		hideCurrent()
		if currentAccess.SelectedIndex() == 1 {
			currentLabel.SetTextAndResize("Current VeraCrypt password")
		} else {
			currentLabel.SetTextAndResize("Current passphrase (if any)")
		}
		setModeItems(currentAccess.SelectedIndex() == 1)
		updateSlot()
		syncFields()
	})
	newAccess.On().CbnSelChange(func() {
		newPhrase.SetText("")
		confirm.SetText("")
		hideNewPhrase()
		hideConfirm()
		plain := newAccess.SelectedIndex() == 1
		if plain {
			newLabel.SetTextAndResize("New VeraCrypt password")
			confirmLabel.SetTextAndResize("Repeat new VeraCrypt password")
		} else {
			newLabel.SetTextAndResize("New passphrase")
			confirmLabel.SetTextAndResize("Repeat new passphrase")
		}
		updateSlot()
		syncFields()
	})
	mode.On().CbnSelChange(syncFields)
	syncFields()

	choose.On().BnClicked(func() {
		if selected, err := openFileDialog(modal.Hwnd(), "Choose a VeraCrypt volume"); err != nil {
			status.SetText(err.Error())
		} else if selected != "" {
			path.SetText(selected)
		}
	})
	cancel.On().BnClicked(func() { closeModal(modal) })
	change.On().BnClicked(func() {
		a.changeAction(modal, status, cancel, change,
			path.Text(), slot.SelectedIndex()+1, pim.Text(),
			currentAccess.SelectedIndex() == 1, current.Text(),
			newAccess.SelectedIndex() == 1, mode.SelectedIndex(),
			newPhrase.Text(), confirm.Text(), newPIM.Text())
	})

	s.attach(modal, combos.onCreated)
	modal.ShowModal()
}

// revealButton adds a Show/Hide button that reveals the text of a password
// edit, like the eye button of the macOS app. The returned func hides the
// text again; call it when the field changes meaning.
func revealButton(s *skin, parent ui.Parent, edit *ui.Edit, x, y int) (hide func()) {
	btn := s.button(parent, buttonPlain, "Show", x, y, 56, 24, colorWindow)
	var mask uintptr // the edit's own password character, saved on reveal
	set := func(show bool) {
		hwnd := edit.Hwnd()
		if show {
			if mask == 0 {
				mask, _ = hwnd.SendMessage(co.EM_GETPASSWORDCHAR, 0, 0)
			}
			hwnd.SendMessage(co.EM_SETPASSWORDCHAR, 0, 0)
			btn.SetText("Hide")
		} else {
			if mask == 0 {
				return // never revealed
			}
			hwnd.SendMessage(co.EM_SETPASSWORDCHAR, win.WPARAM(mask), 0)
			btn.SetText("Show")
		}
		_ = hwnd.InvalidateRect(nil, true)
		_ = btn.Hwnd().InvalidateRect(nil, true)
	}
	btn.On().BnClicked(func() {
		shown, _ := edit.Hwnd().SendMessage(co.EM_GETPASSWORDCHAR, 0, 0)
		set(shown != 0)
	})
	return func() { set(false) }
}

// Choices for the current and the new access in Change password.
const (
	accessYubiKey  = "YubiKey"
	accessPassword = "VeraCrypt password"
)

func (a *app) openPermissions() {
	s := a.theme.newSkin(colorWindow)
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("Permissions").
			Size(ui.Dpi(620, 360)).
			Style(modalStyle),
	)

	s.label(modal, "Permissions", 20, 12, 400, 30, a.theme.fonts.sheet, colorText, colorWindow, co.SS_LEFT)
	ui.NewStatic(modal,
		ui.OptsStatic().
			Text("Windows needs the signed VeraCrypt driver running. Install it once, later starts reuse it.").
			Position(ui.Dpi(20, 50)).
			Size(ui.Dpi(580, 36)))

	status := newReadOnlyBox(modal, 20, 95, 580, 110, true)
	s.text(status, a.theme.fonts.body, colorText, colorCard)
	s.attach(modal, func() {
		status.SetText(a.permissionsStatus())
	})

	install := s.button(modal, buttonPrimary, "Install / start driver", 20, 222, 160, 30, colorWindow)
	recheck := s.button(modal, buttonPlain, "Recheck", 190, 222, 90, 30, colorWindow)
	test := s.button(modal, buttonPlain, "Test YubiKey slot 1", 290, 222, 150, 30, colorWindow)
	elevate := s.button(modal, buttonPlain, "Restart as administrator", 20, 257, 180, 30, colorWindow)
	closeBtn := s.button(modal, buttonPlain, "Close", 520, 257, 90, 30, colorWindow)

	install.On().BnClicked(func() {
		a.installDriverAction(modal, status)
	})
	recheck.On().BnClicked(func() {
		status.SetText(a.permissionsStatus())
		a.refreshAsync(false)
	})
	test.On().BnClicked(func() {
		a.testYubiKeyAction(modal, status)
	})
	elevate.On().BnClicked(func() {
		if err := restartElevated(); err != nil {
			status.SetText(err.Error())
		} else {
			closeModal(modal)
			_ = a.wnd.Hwnd().PostMessage(co.WM_CLOSE, 0, 0)
		}
	})
	closeBtn.On().BnClicked(func() { closeModal(modal) })

	modal.ShowModal()
}

func parsePIM(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("PIM must be a non-negative integer")
	}
	return n, nil
}

func parseSizeValue(value, unit string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("size must be a positive integer")
	}
	if strings.EqualFold(unit, "GB") {
		return n * (1 << 30), nil
	}
	return n * (1 << 20), nil
}

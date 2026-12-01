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
)

var modalStyle = co.WS_CAPTION | co.WS_BORDER | co.WS_CLIPCHILDREN | co.WS_VISIBLE

func closeModal(modal *ui.Modal) {
	_ = modal.Hwnd().PostMessage(co.WM_CLOSE, 0, 0)
}

func (a *app) openMount() {
	s := a.theme.newSkin(colorWindow)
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
		ui.OptsEdit().Position(ui.Dpi(80, 53)).Width(ui.DpiX(350)))
	choose := s.button(modal, buttonPlain, "Choose...", 440, 51, 80, 26, colorWindow)

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 90)))
	slot := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 88)).Width(ui.DpiX(110)))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(260, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(300, 88)).Width(ui.DpiX(100)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Passphrase (optional)").Position(ui.Dpi(20, 125)))
	phrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 123)).Width(ui.DpiX(360)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))

	readonly := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Read-only").Position(ui.Dpi(20, 158)))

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
	cancel.On().BnClicked(func() { closeModal(modal) })
	mount.On().BnClicked(func() {
		slotNo := slot.SelectedIndex() + 1
		a.mountAction(modal, status, cancel, mount,
			path.Text(), slotNo, pim.Text(), phrase.Text(), readonly.IsChecked())
	})

	s.attach(modal, nil)
	modal.ShowModal()
}

func (a *app) openCreate() {
	s := a.theme.newSkin(colorWindow)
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
	unit := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("MB", "GB").Select(0).Position(ui.Dpi(160, 88)).Width(ui.DpiX(70)))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(250, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(290, 88)).Width(ui.DpiX(80)))

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 125)))
	slot := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 123)).Width(ui.DpiX(110)))
	ui.NewStatic(modal, ui.OptsStatic().Text("Filesystem").Position(ui.Dpi(260, 125)))
	fs := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("exFAT", "NTFS").Select(0).Position(ui.Dpi(340, 123)).Width(ui.DpiX(100)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Cipher").Position(ui.Dpi(20, 160)))
	cipher := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("AES", "Serpent", "Twofish").Select(0).Position(ui.Dpi(90, 158)).Width(ui.DpiX(100)))
	ui.NewStatic(modal, ui.OptsStatic().Text("Label").Position(ui.Dpi(210, 160)))
	label := ui.NewEdit(modal,
		ui.OptsEdit().Text("YKVERA").Position(ui.Dpi(260, 158)).Width(ui.DpiX(260)))

	quick := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Quick format (skip encrypted-zero fill)").Position(ui.Dpi(20, 193)))
	noFormat := ui.NewCheckBox(modal,
		ui.OptsCheckBox().Text("Container only (no filesystem)").Position(ui.Dpi(20, 218)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Passphrase (optional)").Position(ui.Dpi(20, 250)))
	phrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 248)).Width(ui.DpiX(440)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	ui.NewStatic(modal, ui.OptsStatic().Text("Repeat passphrase").Position(ui.Dpi(20, 282)))
	confirm := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(160, 280)).Width(ui.DpiX(440)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))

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

	s.attach(modal, nil)
	modal.ShowModal()
}

func (a *app) openChangePassword() {
	s := a.theme.newSkin(colorWindow)
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("Change password").
			Size(ui.Dpi(620, 470)).
			Style(modalStyle),
	)

	s.label(modal, "Change password", 20, 12, 400, 30, a.theme.fonts.sheet, colorText, colorWindow, co.SS_LEFT)
	ui.NewStatic(modal, ui.OptsStatic().Text("Volume file").Position(ui.Dpi(20, 55)))
	path := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(110, 53)).Width(ui.DpiX(400)))
	choose := s.button(modal, buttonPlain, "Choose...", 520, 51, 80, 26, colorWindow)

	ui.NewStatic(modal, ui.OptsStatic().Text("YubiKey slot").Position(ui.Dpi(20, 90)))
	slot := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Slot 1", "Slot 2").Select(0).Position(ui.Dpi(120, 88)).Width(ui.DpiX(110)))
	ui.NewStatic(modal, ui.OptsStatic().Text("PIM").Position(ui.Dpi(260, 90)))
	pim := ui.NewEdit(modal,
		ui.OptsEdit().Text("0").Position(ui.Dpi(300, 88)).Width(ui.DpiX(80)))

	ui.NewStatic(modal, ui.OptsStatic().Text("Current passphrase (if any)").Position(ui.Dpi(20, 125)))
	current := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(210, 123)).Width(ui.DpiX(390)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))

	ui.NewStatic(modal, ui.OptsStatic().Text("New passphrase").Position(ui.Dpi(20, 160)))
	mode := ui.NewComboBox(modal,
		ui.OptsComboBox().Texts("Keep current", "Set new", "Remove").Select(0).Position(ui.Dpi(150, 158)).Width(ui.DpiX(150)))

	ui.NewStatic(modal, ui.OptsStatic().Text("New passphrase").Position(ui.Dpi(20, 195)))
	newPhrase := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(150, 193)).Width(ui.DpiX(450)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))
	ui.NewStatic(modal, ui.OptsStatic().Text("Repeat new passphrase").Position(ui.Dpi(20, 230)))
	confirm := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(180, 228)).Width(ui.DpiX(420)).
			CtrlStyle(co.ES_PASSWORD|co.ES_AUTOHSCROLL))

	ui.NewStatic(modal, ui.OptsStatic().Text("New PIM (empty = keep)").Position(ui.Dpi(20, 265)))
	newPIM := ui.NewEdit(modal,
		ui.OptsEdit().Position(ui.Dpi(180, 263)).Width(ui.DpiX(100)))

	status := newReadOnlyBox(modal, 20, 300, 580, 60, true)
	s.text(status, a.theme.fonts.body, colorText, colorCard)

	cancel := s.button(modal, buttonPlain, "Cancel", 420, 392, 90, 30, colorWindow)
	change := s.button(modal, buttonPrimary, "Change", 520, 392, 90, 30, colorWindow)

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
			path.Text(), slot.SelectedIndex()+1, pim.Text(), current.Text(),
			mode.SelectedIndex(), newPhrase.Text(), confirm.Text(), newPIM.Text())
	})

	s.attach(modal, nil)
	modal.ShowModal()
}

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
			Text("Windows needs the signed VeraCrypt driver running. Install it once; later starts reuse it.").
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

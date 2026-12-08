// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ykvera/internal/vc"
)

// dialog is an AdwDialog with a header bar (Cancel, title, primary button),
// a preferences page and a status line, as GNOME's own dialogs are laid out.
type dialog struct {
	dialog  *adw.Dialog
	page    *adw.PreferencesPage
	cancel  *gtk.Button
	primary *gtk.Button
	status  *gtk.Label
}

// newDialog builds the dialog. With an empty cancel label there is only the
// primary button (Close).
func newDialog(title, primaryLabel, cancelLabel string) *dialog {
	d := &dialog{dialog: adw.NewDialog()}
	d.dialog.SetTitle(title)
	d.dialog.SetContentWidth(600)

	header := adw.NewHeaderBar()
	header.SetShowStartTitleButtons(false)
	header.SetShowEndTitleButtons(false)
	if cancelLabel != "" {
		d.cancel = gtk.NewButtonWithLabel(cancelLabel)
		d.cancel.ConnectClicked(func() { d.close() })
		header.PackStart(d.cancel)
	}
	d.primary = gtk.NewButtonWithLabel(primaryLabel)
	if cancelLabel != "" {
		d.primary.AddCSSClass("suggested-action")
	}
	header.PackEnd(d.primary)

	d.page = adw.NewPreferencesPage()
	view := adw.NewToolbarView()
	view.AddTopBar(header)
	view.SetContent(d.page)
	d.dialog.SetChild(view)
	return d
}

func (d *dialog) onPrimary(f func()) { d.primary.ConnectClicked(f) }

func (d *dialog) present(w *window) { d.dialog.Present(w.win) }

func (d *dialog) close() { d.dialog.ForceClose() }

// addStatus adds the status line at the end of the page and returns it.
func (d *dialog) addStatus() *gtk.Label {
	group := adw.NewPreferencesGroup()
	d.status = gtk.NewLabel("")
	d.status.SetWrap(true)
	d.status.SetXAlign(0)
	d.status.SetSelectable(true)
	group.Add(d.status)
	d.page.Add(group)
	return d.status
}

// setBusy blocks the dialog while an operation runs: the operation may be
// waiting for a touch, and closing would not stop it.
func (d *dialog) setBusy(busy bool) {
	d.primary.SetSensitive(!busy)
	if d.cancel != nil {
		d.cancel.SetSensitive(!busy)
	}
	d.dialog.SetCanClose(!busy)
}

// fileRow is an entry row for a path with a button that opens the file
// chooser (the desktop portal's, through GtkFileChooserNative).
func (w *window) fileRow(title, initial string, save bool, suggested string) *adw.EntryRow {
	row := adw.NewEntryRow()
	row.SetTitle(title)
	row.SetText(initial)
	choose := gtk.NewButtonFromIconName("document-open-symbolic")
	choose.SetTooltipText("Choose…")
	choose.SetVAlign(gtk.AlignCenter)
	choose.AddCSSClass("flat")
	choose.ConnectClicked(func() {
		action, accept := gtk.FileChooserActionOpen, "_Open"
		chooserTitle := "Choose a VeraCrypt volume"
		if save {
			action, accept = gtk.FileChooserActionSave, "_Create"
			chooserTitle = "Create a VeraCrypt volume"
		}
		chooser := gtk.NewFileChooserNative(chooserTitle, &w.win.Window, action, accept, "_Cancel")
		chooser.SetModal(true)
		if save {
			chooser.SetCurrentName(suggested)
		} else {
			volumes := gtk.NewFileFilter()
			volumes.SetName("VeraCrypt volumes (.hc, .tc, .vc)")
			for _, p := range []string{"*.hc", "*.tc", "*.vc", "*.HC", "*.TC", "*.VC"} {
				volumes.AddPattern(p)
			}
			all := gtk.NewFileFilter()
			all.SetName("All files")
			all.AddPattern("*")
			chooser.AddFilter(volumes)
			chooser.AddFilter(all)
		}
		if cur := strings.TrimSpace(row.Text()); cur != "" {
			dir := cur
			if fi, err := os.Stat(cur); err != nil || !fi.IsDir() {
				dir = filepath.Dir(cur)
			}
			_ = chooser.SetCurrentFolder(gio.NewFileForPath(dir))
		}
		chooser.ConnectResponse(func(response int) {
			if response == int(gtk.ResponseAccept) {
				if f := chooser.File(); f != nil && f.Path() != "" {
					row.SetText(f.Path())
				}
			}
			chooser.Destroy()
		})
		chooser.Show()
	})
	row.AddSuffix(choose)
	return row
}

func slotRow() *adw.ComboRow {
	row := adw.NewComboRow()
	row.SetTitle("YubiKey slot")
	row.SetModel(gtk.NewStringList([]string{"Slot 1", "Slot 2"}))
	return row
}

func pimRow(title string) *adw.SpinRow {
	row := adw.NewSpinRowWithRange(0, float64(vc.MaxPIM), 1)
	row.SetTitle(title)
	row.SetSubtitle("0 = VeraCrypt's default")
	return row
}

func comboRow(title string, items ...string) *adw.ComboRow {
	row := adw.NewComboRow()
	row.SetTitle(title)
	row.SetModel(gtk.NewStringList(items))
	return row
}

func switchRow(title, subtitle string) *adw.SwitchRow {
	row := adw.NewSwitchRow()
	row.SetTitle(title)
	if subtitle != "" {
		row.SetSubtitle(subtitle)
	}
	return row
}

func passwordRow(title string) *adw.PasswordEntryRow {
	row := adw.NewPasswordEntryRow()
	row.SetTitle(title)
	return row
}

func group(title, description string, rows ...gtk.Widgetter) *adw.PreferencesGroup {
	g := adw.NewPreferencesGroup()
	if title != "" {
		g.SetTitle(title)
	}
	if description != "" {
		g.SetDescription(description)
	}
	for _, r := range rows {
		g.Add(r)
	}
	return g
}

// openMount shows the Mount dialog, with the path filled in when given.
func (w *window) openMount(initial string) {
	d := newDialog("Mount volume", "Mount", "Cancel")
	path := w.fileRow("Volume file", initial, false, "")
	noKey := switchRow("Use VeraCrypt password (no YubiKey)",
		"For stock VeraCrypt and TrueCrypt volumes, or to recover a ykVera volume with the password from “ykvera-linux show-password”. The volume is not changed.")
	slot := slotRow()
	pim := pimRow("PIM")
	phrase := passwordRow("Passphrase (optional)")
	readOnly := switchRow("Read-only", "")
	d.page.Add(group("", "", path))
	d.page.Add(group("Unlock", "", noKey, slot, pim, phrase))
	d.page.Add(group("Options", "", readOnly))
	status := d.addStatus()

	// The field holds either the YubiKey passphrase or the whole VeraCrypt
	// password: never carry one over as the other. Off every time the dialog
	// opens.
	noKey.Connect("notify::active", func() {
		phrase.SetText("")
		plain := noKey.Active()
		slot.SetSensitive(!plain)
		if plain {
			phrase.SetTitle("VeraCrypt password")
		} else {
			phrase.SetTitle("Passphrase (optional)")
		}
	})
	check := func() {
		p := strings.TrimSpace(path.Text())
		mounted := false
		if p != "" {
			abs, _ := filepath.Abs(p)
			for _, v := range w.volumes {
				if v.BackingFile == abs {
					mounted = true
				}
			}
		}
		d.primary.SetSensitive(p != "" && !mounted)
		if mounted {
			status.SetText("This volume is already mounted. Unmount it or choose another one.")
		} else if strings.HasPrefix(status.Text(), "This volume is already mounted") {
			status.SetText("")
		}
	}
	path.ConnectChanged(check)
	check()

	d.onPrimary(func() {
		w.mountAction(d, mountInput{
			path:      path.Text(),
			slot:      int(slot.Selected()) + 1,
			pim:       int(pim.Value()),
			secret:    phrase.Text(),
			readOnly:  readOnly.Active(),
			noYubiKey: noKey.Active(),
		})
	})
	d.present(w)
	if initial == "" {
		path.GrabFocus()
	} else {
		phrase.GrabFocus()
	}
}

func (w *window) openCreate() {
	d := newDialog("Create volume", "Create", "Cancel")
	initial := ""
	if home, err := os.UserHomeDir(); err == nil {
		initial = filepath.Join(home, "vault.hc")
	}
	path := w.fileRow("New volume file", initial, true, "vault.hc")
	size := adw.NewSpinRowWithRange(1, 1<<20, 1)
	size.SetTitle("Size")
	size.SetValue(500)
	unit := comboRow("Unit", "MB", "GB")
	pim := pimRow("PIM")
	slot := slotRow()
	fs := comboRow("Filesystem", "exFAT", "ext4")
	fs.SetSubtitle("exFAT opens on Linux, macOS and Windows; ext4 only on Linux")
	cipher := comboRow("Cipher", "AES", "Serpent", "Twofish")
	label := adw.NewEntryRow()
	label.SetTitle("Label")
	label.SetText("YKVERA")
	quick := switchRow("Quick format", "Skip the encrypted-zero fill: faster, but shows how much of the volume is used")
	noFormat := switchRow("Container only", "No filesystem")
	phrase := passwordRow("Passphrase (optional)")
	confirm := passwordRow("Repeat passphrase")

	d.page.Add(group("", "", path))
	d.page.Add(group("Volume", "", size, unit, fs, label, cipher, pim))
	d.page.Add(group("YubiKey", "The passphrase is optional: with one, the YubiKey alone does not open the volume.", slot, phrase, confirm))
	d.page.Add(group("Options", "", quick, noFormat))
	status := d.addStatus()

	// Create stays disabled until the two passphrases match, as on macOS.
	check := func() {
		p := strings.TrimSpace(path.Text())
		match := phrase.Text() == confirm.Text()
		exists := false
		if p != "" {
			_, err := os.Stat(p)
			exists = err == nil
		}
		d.primary.SetSensitive(p != "" && match && !exists)
		switch {
		case exists:
			status.SetText("That file already exists. Choose another name.")
		case !match && confirm.Text() != "":
			status.SetText("The passphrases do not match.")
		default:
			status.SetText("")
		}
	}
	path.ConnectChanged(check)
	phrase.ConnectChanged(check)
	confirm.ConnectChanged(check)
	noFormat.Connect("notify::active", func() {
		fs.SetSensitive(!noFormat.Active())
		label.SetSensitive(!noFormat.Active())
	})
	check()

	d.onPrimary(func() {
		units := []int64{1 << 20, 1 << 30}
		w.createAction(d, createInput{
			path:     path.Text(),
			size:     int64(size.Value()) * units[unit.Selected()],
			pim:      int(pim.Value()),
			slot:     int(slot.Selected()) + 1,
			fs:       []string{"exfat", "ext4"}[fs.Selected()],
			cipher:   []string{"aes", "serpent", "twofish"}[cipher.Selected()],
			label:    label.Text(),
			quick:    quick.Active(),
			noFormat: noFormat.Active(),
			phrase:   phrase.Text(),
		})
	})
	d.present(w)
}

const (
	accessYubiKey  = "YubiKey"
	accessPassword = "VeraCrypt password"
)

func (w *window) openChangePassword() {
	d := newDialog("Change password", "Change", "Cancel")
	path := w.fileRow("Volume file", "", false, "")
	slot := slotRow()
	pim := pimRow("Current PIM")

	currentAccess := comboRow("Unlocked with", accessYubiKey, accessPassword)
	current := passwordRow("Current passphrase (if any)")

	newAccess := comboRow("Unlock with", accessYubiKey, accessPassword)
	mode := comboRow("New passphrase", "Keep current", "Set new", "Remove")
	newPhrase := passwordRow("New passphrase")
	confirm := passwordRow("Repeat new passphrase")
	newPIM := adw.NewEntryRow()
	newPIM.SetTitle("New PIM (empty = keep)")
	newPIM.SetInputPurpose(gtk.InputPurposeDigits)
	release := switchRow("I understand: the volume will no longer need the YubiKey",
		"Anyone with the new VeraCrypt password can open it, also with stock VeraCrypt.")

	d.page.Add(group("", "", path, slot, pim))
	d.page.Add(group("Current access", "", currentAccess, current))
	d.page.Add(group("New access", "", newAccess, mode, newPhrase, confirm, newPIM, release))
	status := d.addStatus()

	adopting := false
	setModes := func(adopt bool) {
		setNew := mode.Selected() == 1
		if adopt {
			mode.SetModel(gtk.NewStringList([]string{"None (YubiKey only)", "Set new"}))
		} else {
			mode.SetModel(gtk.NewStringList([]string{"Keep current", "Set new", "Remove"}))
		}
		if setNew {
			mode.SetSelected(1)
		} else {
			mode.SetSelected(0)
		}
		adopting = adopt
	}
	// The new passphrase fields are used only by a VeraCrypt password or by
	// Set new; otherwise they are disabled and cleared.
	sync := func() {
		oldPlain := currentAccess.Selected() == 1
		plain := newAccess.Selected() == 1
		slot.SetSensitive(!oldPlain || !plain)
		mode.SetSensitive(!plain)
		useFields := plain || mode.Selected() == 1
		newPhrase.SetSensitive(useFields)
		confirm.SetSensitive(useFields)
		if !useFields {
			newPhrase.SetText("")
			confirm.SetText("")
		}
		if plain {
			newPhrase.SetTitle("New VeraCrypt password")
			confirm.SetTitle("Repeat new password")
		} else {
			newPhrase.SetTitle("New passphrase")
			confirm.SetTitle("Repeat new passphrase")
		}
		releasing := plain && !oldPlain
		release.SetVisible(releasing)
		if !releasing {
			release.SetActive(false)
		}

		ready := strings.TrimSpace(path.Text()) != ""
		msg := ""
		switch {
		case adopting && plain:
			msg = "Changes the VeraCrypt password. The YubiKey is not used."
		case adopting:
			msg = "Adopting a VeraCrypt password: from now on the YubiKey opens the volume. Choose “Set new” to add a passphrase."
		case plain:
			msg = "Release: the volume will open with the VeraCrypt password alone, in ykVera or stock VeraCrypt."
		default:
			msg = "The current passphrase is kept unless you choose Set new or Remove."
		}
		if useFields && newPhrase.Text() != confirm.Text() && confirm.Text() != "" {
			msg = "The new passphrases do not match."
			ready = false
		}
		if plain && newPhrase.Text() != "" && len(newPhrase.Text()) < 20 {
			msg += " Shorter than 20 characters: VeraCrypt considers this password weak."
		}
		if releasing && !release.Active() {
			ready = false
		}
		for _, v := range w.volumes {
			if abs, _ := filepath.Abs(strings.TrimSpace(path.Text())); v.BackingFile == abs {
				msg = "Unmount the volume before changing its password."
				ready = false
			}
		}
		status.SetText(msg)
		d.primary.SetSensitive(ready)
	}
	currentAccess.Connect("notify::selected", func() {
		current.SetText("")
		if currentAccess.Selected() == 1 {
			current.SetTitle("Current VeraCrypt password")
		} else {
			current.SetTitle("Current passphrase (if any)")
		}
		setModes(currentAccess.Selected() == 1)
		sync()
	})
	newAccess.Connect("notify::selected", func() {
		newPhrase.SetText("")
		confirm.SetText("")
		sync()
	})
	mode.Connect("notify::selected", sync)
	release.Connect("notify::active", sync)
	path.ConnectChanged(sync)
	newPhrase.ConnectChanged(sync)
	confirm.ConnectChanged(sync)
	sync()

	d.onPrimary(func() {
		in := changeInput{
			path:     path.Text(),
			slot:     int(slot.Selected()) + 1,
			pim:      int(pim.Value()),
			oldPlain: currentAccess.Selected() == 1,
			current:  current.Text(),
			newPlain: newAccess.Selected() == 1,
			mode:     int(mode.Selected()),
			newText:  newPhrase.Text(),
			newPIM:   -1,
		}
		if t := strings.TrimSpace(newPIM.Text()); t != "" {
			n, err := strconv.Atoi(t)
			if err != nil || n < 0 || n > vc.MaxPIM {
				status.SetText("The new PIM must be a number between 0 and " + strconv.Itoa(vc.MaxPIM) + ".")
				return
			}
			in.newPIM = n
		}
		w.changeAction(d, in)
	})
	d.present(w)
}

// idle runs f on the UI thread.
func idle(f func()) { glib.IdleAdd(f) }

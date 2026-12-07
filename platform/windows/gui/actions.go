// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"golang.org/x/sys/windows"

	"ykvera/internal/vc"
	"ykvera/internal/windriver"
	"ykvera/internal/winformat"
	"ykvera/internal/winioctl"
	"ykvera/internal/winmount"
	"ykvera/internal/yk"
)

// Hints added when the YubiKey did not open a volume, as in the macOS app.
const (
	hintMountPlain  = `If this is a stock VeraCrypt volume, tick "Use VeraCrypt password (no YubiKey)".`
	hintChangePlain = `If the volume still has a VeraCrypt password, choose "VeraCrypt password" as the current access.`
)

func (a *app) mountAction(
	modal *ui.Modal,
	status *ui.Edit,
	cancel, primary *ui.Button,
	path string,
	slot int,
	pimText, phraseText string,
	readOnly, noYubiKey bool,
) {
	path = strings.TrimSpace(path)
	if path == "" {
		status.SetText("Choose a volume first.")
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	path = abs
	pim, err := parsePIM(pimText)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	// Without the YubiKey, phraseText is the whole VeraCrypt password.
	phrase := []byte(phraseText)
	if noYubiKey {
		if err := winmount.CheckPlainPassword(phrase); err != nil {
			status.SetText(err.Error())
			return
		}
	}
	var mountedAt, macWarning string

	a.startOperation(modal, status, cancel, primary, func(setStatus func(string)) error {
		defer clear(phrase)

		driver, err := a.openDriver(setStatus)
		if err != nil {
			return err
		}
		defer driver.Close()

		if noYubiKey {
			// The YubiKey is never asked and the volume is never changed.
			result, err := winmount.Mount(winmount.Options{
				Path:     path,
				Password: phrase,
				PIM:      pim,
				DriveNo:  -1, // first free letter; 0 would be A:
				ReadOnly: readOnly,
				Driver:   driver,
			})
			if err != nil {
				return winmount.NoYubiKeyHint(err)
			}
			a.logf("opened %s with a VeraCrypt password, without the YubiKey", path)
			mountedAt = result.DriveLetter
			macWarning = macFilesystemWarning(result)
			setStatus("Mounted at " + result.DriveLetter)
			return nil
		}

		unlocker := winmount.NewPassphraseUnlocker(slot, phrase, func() {
			setStatus("Touch your YubiKey.")
		})
		defer unlocker.Close()
		var legacy winmount.PasswordFunc
		if len(phrase) > 0 {
			legacy = unlocker.V1
		}

		result, err := winmount.Mount(winmount.Options{
			Path:               path,
			PIM:                pim,
			DriveNo:            -1, // first free letter; 0 would be A:
			ReadOnly:           readOnly,
			Driver:             driver,
			PasswordFunc:       unlocker.V2,
			LegacyPasswordFunc: legacy,
		})
		if err != nil {
			return winmount.YubiKeyHint(err, hintMountPlain)
		}
		if result.Updated {
			a.logf("updated %s from password format v1 to v2", path)
		} else if result.Legacy && !readOnly {
			a.logf("warning: could not update %s from password format v1 to v2", path)
		}
		mountedAt = result.DriveLetter
		macWarning = macFilesystemWarning(result)
		setStatus("Mounted at " + result.DriveLetter)
		return nil
	}, func() {
		a.logf("mounted %s at %s", path, mountedAt)
		if macWarning != "" {
			a.logf("warning: %s", macWarning)
			a.setStatus(statusWarn, macWarning)
			return
		}
		a.setStatus(statusOK, "Mounted "+filepath.Base(path)+" at "+mountedAt+".")
	})
}

func (a *app) createAction(
	modal *ui.Modal,
	status *ui.Edit,
	cancel, primary *ui.Button,
	path, sizeText, unit, pimText string,
	slot int,
	fs, cipherText, label string,
	quick, noFormat bool,
	phraseText, phraseConfirmText string,
) {
	path = strings.TrimSpace(path)
	if path == "" {
		status.SetText("Choose where to create the volume.")
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	path = abs
	if _, err := os.Stat(path); err == nil {
		status.SetText("That file already exists. Choose another name.")
		return
	}
	size, err := parseSizeValue(sizeText, unit)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	pim, err := parsePIM(pimText)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	cipher, err := vc.ParseCipher(strings.ToLower(cipherText))
	if err != nil {
		status.SetText(err.Error())
		return
	}
	fs = strings.ToLower(strings.TrimSpace(fs))
	if fs != "exfat" && fs != "ntfs" {
		status.SetText("Filesystem must be exFAT or NTFS.")
		return
	}
	if phraseText != phraseConfirmText {
		status.SetText("The passphrases do not match.")
		return
	}
	phrase := []byte(phraseText)

	a.startOperation(modal, status, cancel, primary, func(setStatus func(string)) error {
		defer clear(phrase)

		unlocker := winmount.NewPassphraseUnlocker(slot, phrase, func() {
			setStatus("Touch your YubiKey.")
		})
		defer unlocker.Close()

		var captured []byte
		defer clear(captured)

		pass := func(salt []byte) ([]byte, error) {
			password, err := unlocker.V2(salt)
			if err == nil {
				captured = append([]byte(nil), password...)
			}
			return password, err
		}

		err := vc.Create(path, vc.CreateOptions{
			Size:   size,
			PIM:    pim,
			Cipher: cipher,
			Quick:  quick,
			Progress: func(done, total int64) {
				setStatus(fmt.Sprintf("Writing volume: %d%%", done*100/total))
			},
		}, pass)
		if err != nil {
			return err
		}
		if noFormat {
			setStatus("Container created.")
			return nil
		}

		driver, err := a.openDriver(setStatus)
		if err != nil {
			return err
		}
		defer driver.Close()

		setStatus("Mounting new volume for format...")
		result, err := winmount.Mount(winmount.Options{
			Path:      path,
			Password:  captured,
			PIM:       pim,
			DriveNo:   -1, // first free letter; 0 would be A:
			Driver:    driver,
			NewVolume: true,
		})
		if err != nil {
			return err
		}

		setStatus("Formatting " + result.DriveLetter + "...")
		if err := winformat.Volume(result.DriveLetter, fs, label); err != nil {
			_ = winmount.Unmount(driver, result.DriveNo, true)
			return err
		}
		if err := winmount.Unmount(driver, result.DriveNo, false); err != nil {
			return err
		}
		setStatus("Created " + path)
		return nil
	}, func() {
		a.logf("created %s", path)
		a.setStatus(statusOK, "Created "+path+".")
	})
}

func (a *app) changeAction(
	modal *ui.Modal,
	status *ui.Edit,
	cancel, primary *ui.Button,
	path string,
	slot int,
	pimText string,
	oldPlain bool, currentText string,
	newPlain bool, mode int,
	newText, confirmText, newPIMText string,
) {
	path = strings.TrimSpace(path)
	if path == "" {
		status.SetText("Choose a volume first.")
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		status.SetText(err.Error())
		return
	}
	path = abs
	pim, err := parsePIM(pimText)
	if err != nil {
		status.SetText(err.Error())
		return
	}

	newPIM := pim
	if strings.TrimSpace(newPIMText) != "" {
		newPIM, err = parsePIM(newPIMText)
		if err != nil {
			status.SetText("New " + err.Error())
			return
		}
	}

	// With oldPlain, currentText is the whole VeraCrypt password; otherwise
	// it is the YubiKey passphrase, possibly empty.
	oldSecret := []byte(currentText)
	if oldPlain {
		if err := winmount.CheckPlainPassword(oldSecret); err != nil {
			status.SetText("Current password: " + err.Error())
			return
		}
	}

	// newSecret is the new VeraCrypt password with newPlain, else the new
	// YubiKey passphrase.
	var newSecret []byte
	switch {
	case newPlain:
		if newText != confirmText {
			status.SetText("The new passwords do not match.")
			return
		}
		newSecret = []byte(newText)
		if err := winmount.CheckPlainPassword(newSecret); err != nil {
			status.SetText("New password: " + err.Error())
			return
		}
		if !a.confirmPlainPassword(modal, oldPlain, len(newSecret)) {
			clear(oldSecret)
			clear(newSecret)
			status.SetText("Cancelled: the password was not changed.")
			return
		}
	case mode == 1:
		if newText == "" {
			status.SetText("Enter the new passphrase.")
			return
		}
		if newText != confirmText {
			status.SetText("The new passphrases do not match.")
			return
		}
		newSecret = []byte(newText)
	case mode == 0 && !oldPlain:
		newSecret = append([]byte(nil), oldSecret...)
	default:
		// Remove, or adoption: a VeraCrypt password is not a passphrase to
		// keep, so the volume gets the YubiKey-only password.
		newSecret = nil
	}

	a.startOperation(modal, status, cancel, primary, func(setStatus func(string)) error {
		defer clear(oldSecret)
		defer clear(newSecret)

		mounted, err := a.volumeMounted(path)
		if err != nil {
			return err
		}
		if mounted {
			return errors.New("unmount the volume before changing its password")
		}

		touch := func() { setStatus("Touch your YubiKey.") }
		var newFn vc.PasswordFunc
		if newPlain {
			newFn = constantPassword(newSecret)
		} else {
			newUnlocker := winmount.NewPassphraseUnlocker(slot, newSecret, touch)
			defer newUnlocker.Close()
			newFn = vc.PasswordFunc(newUnlocker.V2)
		}
		rekey := func(oldFn vc.PasswordFunc) error {
			return vc.Rekey(path, pim, oldFn, newPIM, newFn)
		}

		setStatus("Rekeying volume...")
		if oldPlain {
			if err := rekey(constantPassword(oldSecret)); err != nil {
				return winmount.NoYubiKeyHint(err)
			}
		} else {
			oldUnlocker := winmount.NewPassphraseUnlocker(slot, oldSecret, touch)
			defer oldUnlocker.Close()
			err = rekey(vc.PasswordFunc(oldUnlocker.V2))
			if err != nil && errors.Is(err, vc.ErrBadHeader) && len(oldSecret) > 0 {
				if legacyErr := rekey(vc.PasswordFunc(oldUnlocker.V1)); legacyErr == nil {
					a.logf("updated %s from password format v1 to v2", path)
					err = nil
				}
			}
			if err != nil {
				return winmount.YubiKeyHint(err, hintChangePlain)
			}
		}
		switch {
		case newPlain && !oldPlain:
			a.logf("%s no longer needs the YubiKey: the VeraCrypt password alone opens it", path)
		case !newPlain && oldPlain:
			a.logf("%s now needs the YubiKey; the old password no longer opens it", path)
		}
		return nil
	}, func() {
		a.logf("password changed for %s", path)
		a.setStatus(statusOK, "Password changed for "+filepath.Base(path)+".")
	})
}

// confirmPlainPassword asks before a volume gets a typed VeraCrypt password:
// releasing it from the YubiKey needs an explicit yes, and a short password
// gets VeraCrypt's warning.
func (a *app) confirmPlainPassword(modal *ui.Modal, oldPlain bool, size int) bool {
	var text, title string
	if !oldPlain {
		title = "Remove the YubiKey from this volume"
		text = "The volume will no longer need the YubiKey: anyone who has the new " +
			"VeraCrypt password can open it, also with stock VeraCrypt.\n\n"
	}
	if size < winmount.WeakPasswordSize {
		if title == "" {
			title = "Short password"
		}
		text += fmt.Sprintf("The new password is shorter than %d characters: "+
			"VeraCrypt considers such passwords weak.\n\n", winmount.WeakPasswordSize)
	}
	if text == "" {
		return true
	}
	text += "Continue?"
	id, _ := modal.Hwnd().MessageBox(text, title, co.MB_YESNO|co.MB_ICONWARNING|co.MB_DEFBUTTON2)
	return id == co.ID_YES
}

// constantPassword returns a copy of password for any salt.
func constantPassword(password []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) {
		return append([]byte(nil), password...), nil
	}
}

func (a *app) openDriver(setStatus func(string)) (*winioctl.Driver, error) {
	if driver, err := winioctl.Open(); err == nil {
		if err := driver.CheckVersion(); err == nil {
			return driver, nil
		}
		driver.Close()
	}

	if setStatus != nil {
		setStatus("Driver not running, installing/starting it...")
	}
	if _, err := windriver.EnsureLoaded(windriver.Options{}); err != nil {
		return nil, fmt.Errorf("driver not available (run as administrator): %w", err)
	}

	driver, err := winioctl.Open()
	if err != nil {
		return nil, err
	}
	if err := driver.CheckVersion(); err != nil {
		driver.Close()
		return nil, err
	}
	return driver, nil
}

func (a *app) volumeMounted(path string) (bool, error) {
	driver, err := winioctl.Open()
	if err != nil {
		return false, nil
	}
	defer driver.Close()

	volumes, err := winmount.List(driver)
	if err != nil {
		return false, err
	}
	target := filepath.Clean(path)
	for _, volume := range volumes {
		if strings.EqualFold(filepath.Clean(volume.Volume), target) {
			return true, nil
		}
	}
	return false, nil
}

func (a *app) permissionsStatus() string {
	var b strings.Builder

	if status, err := windriver.Query(""); err != nil {
		fmt.Fprintf(&b, "Service: %v\r\n", err)
	} else {
		fmt.Fprintf(&b, "Service %s: exists=%v running=%v\r\n",
			status.ServiceName, status.ServiceExists, status.Running)
	}

	if windows.GetCurrentProcessToken().IsElevated() {
		b.WriteString("Administrator: yes\r\n")
	} else {
		b.WriteString("Administrator: no (driver install needs elevation)\r\n")
	}

	if driver, err := winioctl.Open(); err == nil {
		if version, err := driver.Version(); err == nil {
			fmt.Fprintf(&b, "Driver version: 0x%04x\r\n", version)
		}
		driver.Close()
	} else {
		b.WriteString("Driver device: not available\r\n")
	}

	if yk.Present() {
		b.WriteString("YubiKey: found")
	} else {
		b.WriteString("YubiKey: not found")
	}
	return b.String()
}

func (a *app) installDriverAction(modal *ui.Modal, status *ui.Edit) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	status.SetText("Installing/starting driver...")
	go func() {
		result, err := windriver.EnsureLoaded(windriver.Options{})
		modal.UiThread(func() {
			a.busy.Store(false)
			if err != nil {
				status.SetText(err.Error())
				a.logf("driver error: %v", err)
				return
			}
			status.SetText(fmt.Sprintf("Driver running, version 0x%04x", result.Version))
			a.logf("driver ready (version 0x%04x)", result.Version)
			a.refreshAsync(false)
		})
	}()
}

func (a *app) testYubiKeyAction(modal *ui.Modal, status *ui.Edit) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	status.SetText("Asking YubiKey (slot 1)...")
	go func() {
		response, err := yk.ChallengeResponse(1, make([]byte, 64), func() {
			modal.UiThread(func() { status.SetText("Touch your YubiKey.") })
		})
		modal.UiThread(func() {
			a.busy.Store(false)
			if err != nil {
				status.SetText(err.Error())
				a.logf("YubiKey test failed: %v", err)
				return
			}
			status.SetText("YubiKey okay (slot 1).")
			a.logf("YubiKey test: %x", response)
		})
	}()
}

func restartElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("restart as administrator: %w", err)
	}
	return nil
}

// macFilesystemWarning is the status text for a volume that was mounted
// read-only because it holds a macOS filesystem, or "".
func macFilesystemWarning(result winmount.Result) string {
	if result.MacFilesystem == "" {
		return ""
	}
	return winmount.MacFilesystemWarning(result.MacFilesystem, result.DriveLetter)
}

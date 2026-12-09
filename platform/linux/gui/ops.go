// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"

	"ykvera/internal/linuxmount"
	"ykvera/internal/udisks"
	"ykvera/internal/vc"
	"ykvera/internal/winmount"
)

// Hints added when the YubiKey did not open a volume, as in the macOS app.
const (
	hintMountPlain  = `If this is a stock VeraCrypt volume, turn on “Use VeraCrypt password (no YubiKey)”.`
	hintChangePlain = `If the volume still has a VeraCrypt password, choose “VeraCrypt password” as the current access.`
)

// runOp runs work off the UI thread with the dialog blocked. setStatus may be
// called from work. On success the dialog closes and done runs; on failure
// the error stays in the dialog and goes to the log.
func (w *window) runOp(d *dialog, work func(setStatus func(string)) error, done func()) {
	if !w.busy.CompareAndSwap(false, true) {
		d.status.SetText("Another operation is running.")
		return
	}
	d.setBusy(true)
	setStatus := func(s string) { idle(func() { d.status.SetText(s) }) }
	go func() {
		err := work(setStatus)
		idle(func() {
			w.busy.Store(false)
			d.setBusy(false)
			if err != nil {
				d.status.SetText(err.Error())
				w.logf("error: %v", err)
				w.setStatus(statusError, err.Error())
				return
			}
			d.close()
			done()
			w.refreshAsync(false)
		})
	}()
}

func connectUdisks() (*udisks.Client, error) {
	c, err := udisks.Connect()
	if err != nil {
		return nil, fmt.Errorf("%w. Open Setup for details", err)
	}
	return c, nil
}

func absPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("choose a volume first")
	}
	return filepath.Abs(p)
}

type mountInput struct {
	path      string
	slot, pim int
	secret    string // passphrase, or the VeraCrypt password with noYubiKey
	readOnly  bool
	noYubiKey bool
}

func (w *window) mountAction(d *dialog, in mountInput) {
	path, err := absPath(in.path)
	if err != nil {
		d.status.SetText(err.Error())
		return
	}
	secret := []byte(in.secret)
	if in.noYubiKey {
		if err := winmount.CheckPlainPassword(secret); err != nil {
			d.status.SetText(err.Error())
			return
		}
	}
	var res linuxmount.Result
	w.runOp(d, func(setStatus func(string)) error {
		defer clear(secret)
		client, err := connectUdisks()
		if err != nil {
			return err
		}
		defer client.Close()
		opts := linuxmount.Options{Path: path, PIM: in.pim, ReadOnly: in.readOnly, Backend: client}
		setStatus("Unlocking…")
		if in.noYubiKey {
			// The YubiKey is never asked and the volume is never changed.
			opts.Password = secret
			res, err = linuxmount.Mount(opts)
			return linuxmount.NoYubiKeyHint(err)
		}
		unlocker := winmount.NewPassphraseUnlocker(in.slot, secret, func() { setStatus("Touch your YubiKey.") })
		defer unlocker.Close()
		opts.PasswordFunc = unlocker.V2
		if len(secret) > 0 {
			opts.LegacyPasswordFunc = unlocker.V1
		}
		res, err = linuxmount.Mount(opts)
		return linuxmount.YubiKeyHint(err, hintMountPlain)
	}, func() {
		if in.noYubiKey {
			w.logf("opened %s with a VeraCrypt password, without the YubiKey", path)
		}
		if res.Updated {
			w.logf("updated %s from password format v1 to v2", path)
		} else if res.Legacy && !in.readOnly {
			w.logf("warning: could not update %s from password format v1 to v2", path)
		}
		w.logf("mounted %s at %s", path, res.MountPoint)
		if err := linuxmount.StartWatch(res, path); err != nil {
			w.logf("warning: ejecting %s in the file manager will not close it: %v", path, err)
		}
		msg := "Mounted " + filepath.Base(path) + " at " + res.MountPoint + "."
		if res.TrueCrypt {
			msg += " This is a TrueCrypt volume: Change password converts it to VeraCrypt."
			w.setStatus(statusWarn, msg)
		} else {
			w.setStatus(statusOK, msg)
		}
		w.toast("Mounted " + filepath.Base(path))
	})
}

type createInput struct {
	path              string
	size              int64
	pim, slot         int
	fs, cipher, label string
	quick, noFormat   bool
	phrase            string
}

func (w *window) createAction(d *dialog, in createInput) {
	path, err := absPath(in.path)
	if err != nil {
		d.status.SetText(err.Error())
		return
	}
	if _, err := os.Stat(path); err == nil {
		d.status.SetText("That file already exists. Choose another name.")
		return
	}
	cipher, err := vc.ParseCipher(in.cipher)
	if err != nil {
		d.status.SetText(err.Error())
		return
	}
	phrase := []byte(in.phrase)
	w.runOp(d, func(setStatus func(string)) error {
		defer clear(phrase)
		unlocker := winmount.NewPassphraseUnlocker(in.slot, phrase, func() { setStatus("Touch your YubiKey.") })
		defer unlocker.Close()
		var captured []byte
		defer func() { clear(captured) }()
		pass := func(salt []byte) ([]byte, error) {
			pw, err := unlocker.V2(salt)
			if err == nil {
				captured = append([]byte(nil), pw...)
			}
			return pw, err
		}
		last := -1
		err := vc.Create(path, vc.CreateOptions{
			Size: in.size, PIM: in.pim, Cipher: cipher, Quick: in.quick,
			Progress: func(done, total int64) {
				if pct := int(done * 100 / total); pct != last {
					last = pct
					setStatus(fmt.Sprintf("Writing the volume: %d%%", pct))
				}
			},
		}, pass)
		if err != nil {
			return err
		}
		if in.noFormat {
			return nil
		}
		client, err := connectUdisks()
		if err != nil {
			return linuxmount.DiscardNew(path, err)
		}
		defer client.Close()
		setStatus("Unlocking the new volume…")
		res, err := linuxmount.Mount(linuxmount.Options{
			Path: path, Password: captured, PIM: in.pim, Backend: client, NoMount: true, NewVolume: true,
		})
		if err != nil {
			// Mount has torn down what it set up.
			return linuxmount.DiscardNew(path, err)
		}
		setStatus("Formatting as " + in.fs + "…")
		ferr := client.Format(res.Cleartext, in.fs, udisks.FormatOptions{Label: in.label, TakeOwnership: in.fs == "ext4"})
		cerr := linuxmount.Close(client, res)
		if ferr != nil {
			if in.fs == "exfat" && strings.Contains(strings.ToLower(ferr.Error()), "exfat") {
				ferr = fmt.Errorf("%w\nInstall exfatprogs (mkfs.exfat), or choose ext4", ferr)
			}
			if cerr != nil {
				return fmt.Errorf("%w\n%s has no filesystem and is still open (%v): delete it once it is closed", ferr, path, cerr)
			}
			return linuxmount.DiscardNew(path, ferr)
		}
		return cerr
	}, func() {
		what := in.fs
		if in.noFormat {
			what = "no filesystem"
		}
		w.logf("created %s (%s-XTS, %s)", path, cipher, what)
		w.setStatus(statusOK, "Created "+path+".")
		w.toast("Created " + filepath.Base(path))
	})
}

type changeInput struct {
	path      string
	slot, pim int
	oldPlain  bool
	current   string
	newPlain  bool
	mode      int // YubiKey: 0 keep (none when adopting), 1 set new, 2 remove
	newText   string
	newPIM    int // -1: keep
}

func (w *window) changeAction(d *dialog, in changeInput) {
	path, err := absPath(in.path)
	if err != nil {
		d.status.SetText(err.Error())
		return
	}
	newPIM := in.pim
	if in.newPIM >= 0 {
		newPIM = in.newPIM
	}
	oldSecret := []byte(in.current)
	if in.oldPlain {
		if err := winmount.CheckPlainPassword(oldSecret); err != nil {
			d.status.SetText("Current password: " + err.Error())
			return
		}
	}
	var newSecret []byte
	switch {
	case in.newPlain:
		newSecret = []byte(in.newText)
		if err := winmount.CheckPlainPassword(newSecret); err != nil {
			d.status.SetText("New password: " + err.Error())
			return
		}
	case in.mode == 1:
		if in.newText == "" {
			d.status.SetText("Enter the new passphrase.")
			return
		}
		newSecret = []byte(in.newText)
	case in.mode == 0 && !in.oldPlain:
		newSecret = append([]byte(nil), oldSecret...)
	default:
		// Remove, or adoption: a VeraCrypt password is not a passphrase to
		// keep, so the volume gets the YubiKey-only password.
		newSecret = nil
	}

	updated := false
	w.runOp(d, func(setStatus func(string)) error {
		defer clear(oldSecret)
		defer clear(newSecret)
		if c, err := udisks.Connect(); err == nil {
			_, ferr := linuxmount.Find(c, path)
			c.Close()
			if ferr == nil {
				return errors.New("unmount the volume before changing its password")
			}
		}
		touch := func() { setStatus("Touch your YubiKey.") }
		var newFn vc.PasswordFunc
		if in.newPlain {
			newFn = constantPassword(newSecret)
		} else {
			u := winmount.NewPassphraseUnlocker(in.slot, newSecret, touch)
			defer u.Close()
			newFn = vc.PasswordFunc(u.V2)
		}
		rekey := func(oldFn vc.PasswordFunc) error { return vc.Rekey(path, in.pim, oldFn, newPIM, newFn) }
		setStatus("Changing the password…")
		if in.oldPlain {
			return linuxmount.NoYubiKeyHint(rekey(constantPassword(oldSecret)))
		}
		old := winmount.NewPassphraseUnlocker(in.slot, oldSecret, touch)
		defer old.Close()
		err := rekey(vc.PasswordFunc(old.V2))
		if err != nil && errors.Is(err, vc.ErrBadHeader) && len(oldSecret) > 0 {
			if rekey(vc.PasswordFunc(old.V1)) == nil {
				updated, err = true, nil
			}
		}
		return linuxmount.YubiKeyHint(err, hintChangePlain)
	}, func() {
		if updated {
			w.logf("updated %s from password format v1 to v2", path)
		}
		switch {
		case in.newPlain && !in.oldPlain:
			w.logf("%s no longer needs the YubiKey: the VeraCrypt password alone opens it", path)
		case !in.newPlain && in.oldPlain:
			w.logf("%s now needs the YubiKey; the old password no longer opens it", path)
		}
		w.logf("password changed for %s", path)
		w.setStatus(statusOK, "Password changed for "+filepath.Base(path)+".")
		w.toast("Password changed")
	})
}

func constantPassword(pw []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) { return append([]byte(nil), pw...), nil }
}

// unmount unmounts v; when files are open it names the programs and offers
// to force it.
func (w *window) unmount(v udisks.Volume, force bool) {
	if !w.busy.CompareAndSwap(false, true) {
		return
	}
	name := filepath.Base(v.BackingFile)
	w.setStatus(statusInfo, "Unmounting "+name+"…")
	go func() {
		var err error
		var procs []string
		client, err := connectUdisks()
		if err == nil {
			err = linuxmount.Unmount(client, v, force)
			client.Close()
		}
		if errors.Is(err, linuxmount.ErrFilesOpen) && len(v.MountPoints) > 0 {
			procs = linuxmount.ProcessesUsing(v.MountPoints[0])
		}
		idle(func() {
			w.busy.Store(false)
			switch {
			case err == nil:
				w.logf("unmounted %s", v.BackingFile)
				w.setStatus(statusOK, "Unmounted "+name+".")
				w.toast("Unmounted " + name)
			case errors.Is(err, linuxmount.ErrFilesOpen):
				w.logf("unmount %s: files open %v", v.BackingFile, procs)
				w.setStatus(statusWarn, name+" is in use.")
				w.askForceUnmount(v, procs)
			default:
				w.logf("unmount %s: %v", v.BackingFile, err)
				w.setStatus(statusError, err.Error())
			}
			w.refreshAsync(false)
		})
	}()
}

func (w *window) askForceUnmount(v udisks.Volume, procs []string) {
	body := "Files on the volume are open. Close them and try again."
	if len(procs) > 0 {
		body = "Files on the volume are open in:\n\n" + strings.Join(procs, "\n") + "\n\nClose them and try again."
	}
	body += "\n\nForcing it detaches the volume now; unsaved changes in those programs may be lost."
	alert := adw.NewAlertDialog(filepath.Base(v.BackingFile)+" is in use", body)
	alert.AddResponse("cancel", "_Cancel")
	alert.AddResponse("force", "_Force Unmount")
	alert.SetResponseAppearance("force", adw.ResponseDestructive)
	alert.SetDefaultResponse("cancel")
	alert.SetCloseResponse("cancel")
	alert.ConnectResponse(func(response string) {
		if response == "force" {
			w.unmount(v, true)
		}
	})
	alert.Present(w.win)
}

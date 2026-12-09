// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"ykvera/internal/linuxmount"
	"ykvera/internal/udisks"
	"ykvera/internal/yk"
)

// setupState is what ykVera needs from the system, read off the UI thread.
type setupState struct {
	client        *udisks.Client // open while refreshing, nil afterwards
	udisksErr     error
	udisksVersion string
	tcrypt        bool
	loopRule      bool   // linuxmount.LoopRulePath installed
	udevRule      string // installed rule file, "" if none
	keyErr        error  // nil: one YubiKey, usable
}

// Rules that give the session user the YubiKey's hidraw nodes: ykVera's own,
// or Yubico's from ykpers / yubikey-personalization.
var udevRulePaths = []string{
	"/etc/udev/rules.d/" + yk.UdevRuleName,
	"/usr/lib/udev/rules.d/" + yk.UdevRuleName,
	"/etc/udev/rules.d/69-yubikey.rules",
	"/usr/lib/udev/rules.d/69-yubikey.rules",
	"/lib/udev/rules.d/69-yubikey.rules",
}

func readSetup() setupState {
	var st setupState
	st.client, st.udisksErr = udisks.Connect()
	if st.client != nil {
		st.udisksVersion = st.client.Version()
	}
	st.tcrypt = linuxmount.TcryptEnabled()
	st.loopRule = linuxmount.LoopRuleInstalled()
	for _, p := range udevRulePaths {
		if _, err := os.Stat(p); err == nil {
			st.udevRule = p
			break
		}
	}
	st.keyErr = yk.Status()
	return st
}

func listVolumes(c *udisks.Client) ([]udisks.Volume, error) {
	return linuxmount.List(c)
}

func (st setupState) yubiKeyText() string {
	switch {
	case st.keyErr == nil:
		return "YubiKey found"
	case errors.Is(st.keyErr, yk.ErrNoPermission):
		return "YubiKey: no permission"
	case errors.Is(st.keyErr, yk.ErrNoKey):
		return "YubiKey not found"
	default:
		return "YubiKey: " + strings.TrimPrefix(st.keyErr.Error(), "yk: ")
	}
}

// problem is the banner text for the first thing that stops ykVera, or "".
func (st setupState) problem() string {
	switch {
	case st.udisksErr != nil:
		return "udisks2 is not running: ykVera cannot mount volumes."
	case !st.tcrypt:
		return "VeraCrypt support in udisks is off."
	case !st.loopRule:
		return "VeraCrypt support is incomplete: the desktop may ask for the volume password too."
	case errors.Is(st.keyErr, yk.ErrNoPermission):
		return "ykVera has no permission to use the YubiKey."
	}
	return ""
}

// summary is one log line; refresh logs it when it changes.
func (st setupState) summary() string {
	udisksText := "udisks2 " + st.udisksVersion
	if st.udisksErr != nil {
		udisksText = "udisks2 not available"
	}
	tcrypt := "VeraCrypt support on"
	switch {
	case !st.tcrypt:
		tcrypt = "VeraCrypt support off"
	case !st.loopRule:
		tcrypt = "VeraCrypt support on, automount rule missing"
	}
	return fmt.Sprintf("%s, %s, %s", udisksText, tcrypt, st.yubiKeyText())
}

// openSetup shows the state of each requirement with a button to fix it.
func (w *window) openSetup() {
	d := newDialog("Setup", "Close", "")
	d.dialog.SetContentWidth(560)
	st := w.setup
	var status *gtk.Label // added last, below the groups

	udisksGroup := adw.NewPreferencesGroup()
	udisksGroup.SetTitle("Mounting")
	udisksGroup.SetDescription("udisks2 mounts the volumes for the user of the active local session, with dm-crypt in the kernel. No root is needed.")
	udisksRow := adw.NewActionRow()
	udisksRow.SetTitle("udisks2")
	if st.udisksErr != nil {
		udisksRow.SetSubtitle("Not available. Install the udisks2 package (every desktop distribution ships it).")
		udisksRow.AddPrefix(stateIcon(false))
	} else {
		udisksRow.SetSubtitle("Version " + st.udisksVersion)
		udisksRow.AddPrefix(stateIcon(true))
	}
	udisksGroup.Add(udisksRow)

	tcryptRow := adw.NewActionRow()
	tcryptRow.SetTitle("VeraCrypt support")
	tcryptRow.AddPrefix(stateIcon(st.tcrypt && st.loopRule))
	switch {
	case st.tcrypt && st.loopRule:
		tcryptRow.SetSubtitle(linuxmount.TcryptConf + " and " + linuxmount.LoopRulePath + " exist.")
	case st.tcrypt:
		tcryptRow.SetSubtitle("The udev rule that stops the desktop from asking for the volume password too is missing. Installing it asks for the administrator password once.")
	default:
		tcryptRow.SetSubtitle("udisks tries VeraCrypt only when " + linuxmount.TcryptConf + " exists. A udev rule stops the desktop from asking for the volume password too. Enabling both asks for the administrator password once.")
	}
	if !st.tcrypt || !st.loopRule {
		enable := gtk.NewButtonWithLabel("Enable")
		enable.SetVAlign(gtk.AlignCenter)
		enable.AddCSSClass("suggested-action")
		enable.ConnectClicked(func() { w.enableVeraCrypt(d, status, !st.tcrypt) })
		tcryptRow.AddSuffix(enable)
	}
	udisksGroup.Add(tcryptRow)
	d.page.Add(udisksGroup)

	keyGroup := adw.NewPreferencesGroup()
	keyGroup.SetTitle("YubiKey")
	keyGroup.SetDescription("Linux gives the YubiKey's OTP interface to root only. A udev rule gives it to the user at the machine.")
	ruleRow := adw.NewActionRow()
	ruleRow.SetTitle("udev rule")
	ruleRow.AddPrefix(stateIcon(st.udevRule != ""))
	if st.udevRule != "" {
		ruleRow.SetSubtitle(st.udevRule)
	} else {
		ruleRow.SetSubtitle("Not installed. Installing it asks for the administrator password; then unplug and replug the YubiKey.")
		install := gtk.NewButtonWithLabel("Install")
		install.SetVAlign(gtk.AlignCenter)
		install.AddCSSClass("suggested-action")
		install.ConnectClicked(func() { w.installUdevRule(d, status) })
		ruleRow.AddSuffix(install)
	}
	keyGroup.Add(ruleRow)

	keyRow := adw.NewActionRow()
	keyRow.SetTitle("YubiKey")
	keyRow.SetSubtitle(st.yubiKeyText())
	keyRow.AddPrefix(stateIcon(st.keyErr == nil))
	test := gtk.NewButtonWithLabel("Test slot 1")
	test.SetVAlign(gtk.AlignCenter)
	test.ConnectClicked(func() { w.testYubiKey(d, status) })
	keyRow.AddSuffix(test)
	keyGroup.Add(keyRow)
	d.page.Add(keyGroup)
	status = d.addStatus()

	d.onPrimary(func() { d.close() })
	d.present(w)
}

func stateIcon(ok bool) *gtk.Image {
	if ok {
		img := gtk.NewImageFromIconName("object-select-symbolic")
		img.AddCSSClass("success")
		return img
	}
	img := gtk.NewImageFromIconName("dialog-warning-symbolic")
	img.AddCSSClass("warning")
	return img
}

// runFix runs a privileged command through pkexec (polkit asks for the
// administrator password), then refreshes and reopens the setup dialog.
// cleanup, if set, runs when the command has finished.
func (w *window) runFix(d *dialog, status *gtk.Label, working string, argv []string, done string, cleanup func()) {
	if !w.busy.CompareAndSwap(false, true) {
		if cleanup != nil {
			cleanup()
		}
		return
	}
	status.SetText(working)
	go func() {
		out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		if cleanup != nil {
			cleanup()
		}
		glib.IdleAdd(func() {
			w.busy.Store(false)
			if err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				status.SetText("Failed: " + msg)
				w.logf("setup: %s: %s", argv[0]+" "+argv[1], msg)
				return
			}
			w.logf("setup: %s", done)
			w.toast(done)
			d.close()
			w.refreshAsync(false)
			glib.TimeoutAdd(600, func() bool {
				w.openSetup()
				return false
			})
		})
	}()
}

// installUdevRule writes the rule to a private temporary file and installs it
// with one pkexec call, which also reloads udev and re-applies the rules to
// the hidraw devices.
func (w *window) installUdevRule(d *dialog, status *gtk.Label) {
	dir, err := os.MkdirTemp("", "ykvera-udev-")
	if err != nil {
		status.SetText(err.Error())
		return
	}
	cleanup := func() { os.RemoveAll(dir) }
	src := filepath.Join(dir, yk.UdevRuleName)
	if err := os.WriteFile(src, []byte(yk.UdevRule), 0o644); err != nil {
		cleanup()
		status.SetText(err.Error())
		return
	}
	dst := "/etc/udev/rules.d/" + yk.UdevRuleName
	script := fmt.Sprintf("install -m 644 %s %s && udevadm control --reload && udevadm trigger --subsystem-match=hidraw --action=change",
		shellQuote(src), shellQuote(dst))
	w.runFix(d, status, "Installing the udev rule…", []string{"pkexec", "sh", "-c", script},
		"udev rule installed. If the YubiKey still has no permission, unplug and replug it.", cleanup)
}

// enableVeraCrypt installs the loop udev rule and, with conf, creates
// TcryptConf, in one pkexec call. udisksd reads TcryptConf only when it
// starts, so a new one restarts it: mounted volumes stay mounted.
func (w *window) enableVeraCrypt(d *dialog, status *gtk.Label, conf bool) {
	dir, err := os.MkdirTemp("", "ykvera-udev-")
	if err != nil {
		status.SetText(err.Error())
		return
	}
	cleanup := func() { os.RemoveAll(dir) }
	src := filepath.Join(dir, linuxmount.LoopRuleName)
	if err := os.WriteFile(src, []byte(linuxmount.LoopRule), 0o644); err != nil {
		cleanup()
		status.SetText(err.Error())
		return
	}
	script := fmt.Sprintf("install -m 644 %s %s && udevadm control --reload",
		shellQuote(src), shellQuote(linuxmount.LoopRulePath))
	if conf {
		script += fmt.Sprintf(" && mkdir -p %s && touch %s && { systemctl try-restart udisks2.service || true; }",
			shellQuote(filepath.Dir(linuxmount.TcryptConf)), shellQuote(linuxmount.TcryptConf))
	}
	w.runFix(d, status, "Enabling VeraCrypt support…", []string{"pkexec", "sh", "-c", script},
		"VeraCrypt support enabled.", cleanup)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (w *window) testYubiKey(d *dialog, status *gtk.Label) {
	if !w.busy.CompareAndSwap(false, true) {
		return
	}
	status.SetText("Asking the YubiKey (slot 1)…")
	go func() {
		_, err := yk.ChallengeResponse(1, make([]byte, 64), func() {
			glib.IdleAdd(func() { status.SetText("Touch your YubiKey.") })
		})
		glib.IdleAdd(func() {
			w.busy.Store(false)
			if err != nil {
				status.SetText(err.Error())
				w.logf("YubiKey test failed: %v", err)
				return
			}
			status.SetText("The YubiKey answered on slot 1.")
			w.logf("YubiKey test: slot 1 answered")
		})
	}()
}

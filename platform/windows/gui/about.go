// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

// About mirrors the macOS panel (MenuLayout.showAbout in gui/YkVeraApp.swift):
// name, version, copyright and link. It opens from the window's system menu
// and from the version label in the header.

const (
	aboutURL       = "https://www.flare.it"
	aboutCopyright = "© Flare 2026"
	driverCredit   = "Uses the VeraCrypt 1.26.31 driver by IDRIX, unmodified."

	// System menu command IDs must be below 0xF000 with the low four bits clear.
	sysMenuAbout = 0x0010
)

var procGetSystemMenu = user32.NewProc("GetSystemMenu")

// addAboutToSystemMenu appends "About ykVera..." to the window menu
// (Alt+Space or the icon in the title bar).
func (a *app) addAboutToSystemMenu() {
	r, _, _ := procGetSystemMenu.Call(uintptr(a.wnd.Hwnd()), 0)
	if r == 0 {
		return
	}
	menu := win.HMENU(r)
	appendSeparator(menu)
	appendMenu(menu, sysMenuAbout, "About ykVera...", true)
}

// handleSysCommand opens About for its menu item and leaves every other
// system command (move, minimize, close...) to DefWindowProc.
func (a *app) handleSysCommand(p ui.Wm) uintptr {
	if p.WParam&0xfff0 == sysMenuAbout {
		a.openAbout()
		return 0
	}
	return a.wnd.Hwnd().DefWindowProc(co.WM_SYSCOMMAND, p.WParam, p.LParam)
}

func (a *app) openAbout() {
	s := a.theme.newSkin(colorWindow)
	f := a.theme.fonts
	modal := ui.NewModal(a.wnd,
		ui.OptsModal().
			ClassBrush(a.theme.brush(colorWindow)).
			Title("About ykVera").
			Size(ui.Dpi(360, 250)).
			Style(modalStyle),
	)

	center := co.SS_CENTER
	s.label(modal, "ykVera", 20, 22, 320, 38, f.title, colorText, colorWindow, center)
	s.label(modal, "Version "+buildVersion+" for Windows", 20, 64, 320, 20, f.body, colorSecondary, colorWindow, center)
	s.label(modal, driverCredit, 20, 96, 320, 20, f.small, colorSecondary, colorWindow, center)
	s.label(modal, aboutCopyright, 20, 128, 320, 18, f.small, colorSecondary, colorWindow, center)
	link := s.label(modal, aboutURL, 110, 148, 140, 18, f.link, colorLink, colorWindow, center)

	ok := s.button(modal, buttonPrimary, "OK", 135, 196, 90, 30, colorWindow)

	link.On().StnClicked(func() { openURL(a.wnd.Hwnd(), aboutURL) })
	ok.On().BnClicked(func() { closeModal(modal) })
	s.attach(modal, nil)
	modal.ShowModal()
}

func openURL(owner win.HWND, url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	target, _ := windows.UTF16PtrFromString(url)
	_ = windows.ShellExecute(windows.Handle(owner), verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

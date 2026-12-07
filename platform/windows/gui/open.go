// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/x/winsh"
	"golang.org/x/sys/windows"
)

// Opening a volume from outside the app, as on macOS: a file dropped on the
// window, or passed on the command line by Explorer's "Open with". A second
// ykVera started with a file hands it to the running one and exits.

// mainClassName is the window class of the dashboard, so a second instance
// can find the first.
const mainClassName = "ykVera.Main"

// copyDataOpenVolume tags the WM_COPYDATA that carries a volume path ("ykvo").
const copyDataOpenVolume = 0x796b766f

// wmCopyGlobalData is WM_COPYGLOBALDATA, which carries a drop to an elevated
// window. It has no constant in windigo.
const wmCopyGlobalData co.WM = 0x0049

var (
	procIsWindowEnabled          = user32.NewProc("IsWindowEnabled")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

// volumeArg returns the volume passed on the command line, if any.
func volumeArg() string {
	for _, arg := range os.Args[1:] {
		if arg != "" && !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// forwardToRunningInstance hands path to an ykVera already running and
// reports whether it took it.
func forwardToRunningInstance(path string) bool {
	hwnd, ok := win.FindWindow(win.ClassNameStr(mainClassName), "")
	if !ok {
		return false
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	data, err := windows.UTF16FromString(path)
	if err != nil {
		return false
	}
	cds := win.COPYDATASTRUCT{
		DwData: copyDataOpenVolume,
		CbData: uint32(len(data) * 2),
		LpData: uintptr(unsafe.Pointer(&data[0])),
	}
	// Let the running instance come to the front: a process that is not in
	// the foreground cannot do it on its own. ASFW_ANY is (DWORD)-1.
	procAllowSetForegroundWindow.Call(uintptr(^uint32(0)))
	ret, _ := hwnd.SendMessage(co.WM_COPYDATA, 0, win.LPARAM(unsafe.Pointer(&cds)))
	runtime.KeepAlive(data)
	return ret != 0
}

// setupOpenVolume accepts dropped files and paths from other instances. It
// runs after the window exists.
func (a *app) setupOpenVolume() {
	hwnd := a.wnd.Hwnd()
	// "Restart as administrator" runs elevated; Explorer and a second,
	// normal instance do not. Let their messages through.
	for _, msg := range []co.WM{co.WM_DROPFILES, co.WM_COPYDATA, wmCopyGlobalData} {
		_, _ = hwnd.ChangeWindowMessageFilterEx(msg, co.MSGFLT_ALLOW)
	}
	winsh.DragAcceptFiles(hwnd, true)

	if path := volumeArg(); path != "" {
		// After the window shows: a modal cannot open inside WM_CREATE.
		go a.wnd.UiThread(func() { a.openVolume(path) })
	}
}

func (a *app) openVolumeEvents() {
	a.wnd.On().WmDropFiles(func(p ui.WmDropFiles) {
		hDrop := p.HDrop()
		files, _ := hDrop.DragQueryFile()
		hDrop.DragFinish()
		if len(files) > 0 {
			a.openVolume(files[0])
		}
	})
	a.wnd.On().WmCopyData(func(p ui.WmCopyData) bool {
		cds := p.CopyDataStruct()
		if cds == nil || cds.DwData != copyDataOpenVolume || cds.CbData < 2 || cds.CbData%2 != 0 {
			return false
		}
		// LpData is a uintptr in windigo; read it as the pointer it is.
		ptr := *(*unsafe.Pointer)(unsafe.Pointer(&cds.LpData))
		data := unsafe.Slice((*uint16)(ptr), cds.CbData/2)
		path := windows.UTF16ToString(data)
		// The sender waits for the reply: open the dialog after answering.
		go a.wnd.UiThread(func() { a.openVolume(path) })
		return true
	})
}

// openVolume shows the Mount dialog with path preset. Directories are
// ignored, as on macOS. While a dialog or an operation is running, the path
// is only logged.
func (a *app) openVolume(path string) {
	hwnd := a.wnd.Hwnd()
	if hwnd.IsIconic() {
		hwnd.ShowWindow(co.SW_RESTORE)
	}
	hwnd.SetForegroundWindow()

	info, err := os.Stat(path)
	if err != nil {
		a.logf("cannot open %s: %v", path, err)
		return
	}
	if info.IsDir() {
		a.logf("%s is a folder, not a volume", path)
		return
	}
	if a.busy.Load() || !windowEnabled(hwnd) {
		a.logf("close the open dialog first, then open %s again", path)
		hwnd.FlashWindow(true)
		return
	}
	a.openMount(path)
}

// windowEnabled is IsWindowEnabled: an open modal or message box disables
// the dashboard.
func windowEnabled(hwnd win.HWND) bool {
	ret, _, _ := procIsWindowEnabled.Call(uintptr(hwnd))
	return ret != 0
}

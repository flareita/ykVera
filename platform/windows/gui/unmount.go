// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"

	"ykvera/internal/winioctl"
	"ykvera/internal/winmount"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procAppendMenuW = user32.NewProc("AppendMenuW")
)

const (
	menuOpen = 1 + iota
	menuUnmount
	menuForce
	menuUnmountAll
)

type unmountResult struct {
	letter string
	err    error
	users  []string // processes with files open, when err is ErrFilesOpen
}

func driveNumber(letter string) (int, bool) {
	l := strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(letter)), ":")
	if len(l) != 1 || l[0] < 'A' || l[0] > 'Z' {
		return 0, false
	}
	return int(l[0] - 'A'), true
}

// selectedDrive returns the drive letter ("E:") of the selected row.
func (a *app) selectedDrive() (string, bool) {
	items := a.volumes.SelectedItems()
	if len(items) == 0 {
		return "", false
	}
	letter := strings.TrimSpace(items[0].Text(0))
	if _, ok := driveNumber(letter); !ok {
		return "", false
	}
	return letter, true
}

func (a *app) unmountSelected(force bool) {
	letter, ok := a.selectedDrive()
	if !ok {
		a.setStatus(statusInfo, "Select a mounted volume first.")
		return
	}
	if force && !a.confirmForce(letter, nil) {
		return
	}
	a.unmountDrives([]string{letter}, force)
}

func (a *app) unmountAll() {
	var letters []string
	for i := 0; i < a.volumes.ItemCount(); i++ {
		letters = append(letters, a.volumes.Item(i).Text(0))
	}
	if len(letters) > 0 {
		a.unmountDrives(letters, false)
	}
}

// unmountDrives runs the dismount off the UI thread: the driver locks and
// dismounts the filesystem, and winmount retries for a moment while Explorer
// or the indexer still hold a handle.
func (a *app) unmountDrives(letters []string, force bool) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	a.setActionsEnabled(false)
	a.setStatus(statusInfo, "Unmounting "+strings.Join(letters, ", ")+"...")

	go func() {
		results := make([]unmountResult, 0, len(letters))
		driver, err := winioctl.Open()
		if err != nil {
			for _, letter := range letters {
				results = append(results, unmountResult{letter: letter, err: err})
			}
		} else {
			for _, letter := range letters {
				driveNo, _ := driveNumber(letter)
				r := unmountResult{letter: letter, err: winmount.Unmount(driver, driveNo, force)}
				if errors.Is(r.err, winioctl.ErrFilesOpen) {
					users, err := winmount.ProcessesUsing(letter+`\`, 5000)
					if err != nil {
						users = []string{"(could not check: " + err.Error() + ")"}
					}
					if users == nil {
						users = []string{} // checked, nothing found
					}
					r.users = users
				}
				results = append(results, r)
			}
			driver.Close()
		}

		a.wnd.UiThread(func() {
			a.busy.Store(false)
			a.setActionsEnabled(true)
			a.unmountFinished(results, force)
			a.refreshAsync(false)
		})
	}()
}

func (a *app) unmountFinished(results []unmountResult, force bool) {
	var done, inUse []string
	var failed []unmountResult
	for _, r := range results {
		switch {
		case r.err == nil:
			done = append(done, r.letter)
			a.logf("unmounted %s", r.letter)
		case errors.Is(r.err, winioctl.ErrFilesOpen):
			inUse = append(inUse, r.letter)
			if len(r.users) > 0 {
				a.logf("unmount %s: files open by %s", r.letter, strings.Join(r.users, ", "))
			} else {
				a.logf("unmount %s: files are still open (Windows does not say by which program)", r.letter)
			}
		default:
			failed = append(failed, r)
			a.logf("unmount %s: %v", r.letter, r.err)
		}
	}

	switch {
	case len(failed) > 0:
		a.setStatus(statusError, fmt.Sprintf("Could not unmount %s: %v", failed[0].letter, failed[0].err))
	case len(inUse) > 0:
		a.setStatus(statusWarn, strings.Join(inUse, ", ")+
			" is still in use. Close the files and Explorer windows open on it, then try again.")
	default:
		a.setStatus(statusOK, "Unmounted "+strings.Join(done, ", ")+".")
	}

	// A single volume the user asked for: offer to force it. For "Unmount
	// all" the busy drives are only reported; Force is in the context menu.
	if !force && len(results) == 1 && len(inUse) == 1 && a.confirmForce(inUse[0], results[0].users) {
		a.unmountDrives(inUse, true)
	}
}

// confirmForce asks before a forced unmount. users is nil when the user chose
// Force directly, and the list of programs found after a failed attempt.
func (a *app) confirmForce(letter string, users []string) bool {
	text := ""
	switch {
	case users == nil:
	case len(users) == 0:
		text = letter + " is still in use, but Windows does not say by which program " +
			"(it can be the antivirus, the search indexer or a folder open in a terminal).\n\n"
	default:
		text = letter + " is in use by:\n    " + strings.Join(users, "\n    ") + "\n\n" +
			"Close the files in these programs, then try again.\n\n"
	}
	text += "Force the unmount of " + letter + "? Data that a program has not saved yet can be lost.\n\n" +
		"Choose No to keep the volume mounted."
	id, _ := a.wnd.Hwnd().MessageBox(text, "Force unmount "+letter,
		co.MB_YESNO|co.MB_ICONWARNING|co.MB_DEFBUTTON2)
	return id == co.ID_YES
}

func (a *app) openDrive(letter string) {
	if _, ok := driveNumber(letter); !ok {
		return
	}
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(letter + `\`)
	err := windows.ShellExecute(windows.Handle(a.wnd.Hwnd()), verb, file, nil, nil, windows.SW_SHOWNORMAL)
	if err != nil {
		a.setStatus(statusError, "Could not open "+letter+": "+err.Error())
	}
}

// volumeMenu shows the right-click menu for the row at index (-1: empty area).
func (a *app) volumeMenu(index int) {
	if index >= 0 {
		a.volumes.Item(index).Select(true)
	}
	letter, selected := a.selectedDrive()
	selected = selected && index >= 0
	busy := a.busy.Load()

	menu, err := win.CreatePopupMenu()
	if err != nil {
		return
	}
	defer menu.DestroyMenu()

	suffix := ""
	if selected {
		suffix = " " + letter
	}
	appendMenu(menu, menuOpen, "Open in Explorer", selected)
	appendMenu(menu, menuUnmount, "Unmount"+suffix, selected && !busy)
	appendMenu(menu, menuForce, "Force unmount"+suffix+"...", selected && !busy)
	appendSeparator(menu)
	appendMenu(menu, menuUnmountAll, "Unmount all", a.volumes.ItemCount() > 0 && !busy)

	hwnd := a.wnd.Hwnd()
	pt, _ := win.GetCursorPos()
	hwnd.SetForegroundWindow()
	cmd, _ := menu.TrackPopupMenu(co.TPM_RETURNCMD|co.TPM_RIGHTBUTTON, int(pt.X), int(pt.Y), hwnd)
	_ = hwnd.PostMessage(co.WM_NULL, 0, 0)

	switch cmd {
	case menuOpen:
		a.openDrive(letter)
	case menuUnmount:
		a.unmountSelected(false)
	case menuForce:
		a.unmountSelected(true)
	case menuUnmountAll:
		a.unmountAll()
	}
}

func appendMenu(menu win.HMENU, id int, text string, enabled bool) {
	flags := co.MF_STRING
	if !enabled {
		flags |= co.MF_GRAYED
	}
	ptr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	procAppendMenuW.Call(uintptr(menu), uintptr(flags), uintptr(id), uintptr(unsafe.Pointer(ptr)))
}

func appendSeparator(menu win.HMENU) {
	procAppendMenuW.Call(uintptr(menu), uintptr(co.MF_SEPARATOR), 0, 0)
}

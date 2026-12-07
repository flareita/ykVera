// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package winmount

import (
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// closeExplorerWindows follows VeraCrypt's CloseVolumeExplorerWindows
// (src/Common/Dlgcode.c): it asks every Explorer window that shows the drive
// to close, matching the window title or the text of a child window such as
// the address bar. It returns how many windows were asked to close.
//
// Like VeraCrypt it closes the whole window, so on Windows 11 other tabs in
// that window close too.

const (
	wmClose            = 0x0010
	wmGetText          = 0x000D
	childTextTimeoutMs = 100
)

var (
	procPostMessageW = user32.NewProc("PostMessageW")

	explorerMu     sync.Mutex
	explorerNeedle []string
	explorerTop    windows.HWND
	explorerClosed int

	explorerTopCallback   = windows.NewCallback(explorerTopEnum)
	explorerChildCallback = windows.NewCallback(explorerChildEnum)
)

func closeExplorerWindows(driveNo int) int {
	if driveNo < 0 || driveNo > 25 {
		return 0
	}
	letter := string(rune('A' + driveNo))

	explorerMu.Lock()
	defer explorerMu.Unlock()
	// "Y:\" appears in paths and the address bar, "(Y:)" in the title of
	// the drive root ("VAULT (Y:)").
	explorerNeedle = []string{letter + `:\`, "(" + letter + ":)"}
	explorerClosed = 0
	_ = windows.EnumWindows(explorerTopCallback, nil)
	return explorerClosed
}

func explorerTopEnum(hwnd windows.HWND, _ uintptr) uintptr {
	if windowClass(hwnd) != "CabinetWClass" {
		return 1
	}
	if matchesDrive(windowText(hwnd)) {
		closeWindow(hwnd)
		return 1
	}
	explorerTop = hwnd
	windows.EnumChildWindows(hwnd, explorerChildCallback, nil)
	return 1
}

func explorerChildEnum(hwnd windows.HWND, _ uintptr) uintptr {
	if matchesDrive(windowText(hwnd)) {
		closeWindow(explorerTop)
		return 0
	}
	return 1
}

func matchesDrive(text string) bool {
	text = strings.ToUpper(text)
	for _, needle := range explorerNeedle {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func closeWindow(hwnd windows.HWND) {
	procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
	explorerClosed++
}

func windowClass(hwnd windows.HWND) string {
	var buf [256]uint16
	n, err := windows.GetClassName(hwnd, &buf[0], int32(len(buf)))
	if err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// windowText reads the text with WM_GETTEXT, which also works for controls
// of another process; the timeout skips hung windows.
func windowText(hwnd windows.HWND) string {
	var buf [windows.MAX_PATH]uint16
	var copied uintptr
	r, _, _ := procSendMessageTimeoutW.Call(
		uintptr(hwnd),
		wmGetText,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
		smtoAbortIfHung,
		childTextTimeoutMs,
		uintptr(unsafe.Pointer(&copied)),
	)
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

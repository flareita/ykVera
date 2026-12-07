// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"fmt"
	"unicode/utf16"
	"unsafe"

	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

var (
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")

	procGetOpenFileName      = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileName      = comdlg32.NewProc("GetSaveFileNameW")
	procCommDlgExtendedError = comdlg32.NewProc("CommDlgExtendedError")
)

const (
	ofnOverwritePrompt = 0x00000002
	ofnHideReadOnly    = 0x00000004
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
)

type openFileName struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        unsafe.Pointer
	DwReserved        uint32
	FlagsEx           uint32
}

func openFileDialog(owner win.HWND, title string) (string, error) {
	return showFileDialog(owner, title, "", false)
}

func saveFileDialog(owner win.HWND, title, defaultName string) (string, error) {
	return showFileDialog(owner, title, defaultName, true)
}

func showFileDialog(owner win.HWND, title, initial string, save bool) (string, error) {
	fileBuf := make([]uint16, 1024)
	if initial != "" {
		copy(fileBuf, utf16.Encode([]rune(initial)))
	}

	filter := utf16.Encode([]rune(
		"VeraCrypt volumes (*.hc)\x00*.hc\x00All files (*.*)\x00*.*\x00\x00"))

	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return "", err
	}
	defExtPtr, _ := windows.UTF16PtrFromString("hc")

	flags := uint32(ofnExplorer | ofnNoChangeDir | ofnPathMustExist)
	if save {
		flags |= ofnOverwritePrompt | ofnHideReadOnly
	} else {
		flags |= ofnFileMustExist
	}

	ofn := openFileName{
		LStructSize: uint32(unsafe.Sizeof(openFileName{})),
		HwndOwner:   uintptr(owner),
		LpstrFilter: &filter[0],
		LpstrFile:   &fileBuf[0],
		NMaxFile:    uint32(len(fileBuf)),
		LpstrTitle:  titlePtr,
		LpstrDefExt: defExtPtr,
		Flags:       flags,
	}

	proc := procGetOpenFileName
	if save {
		proc = procGetSaveFileName
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		code, _, _ := procCommDlgExtendedError.Call()
		if code == 0 {
			return "", nil
		}
		return "", fmt.Errorf("file dialog error 0x%x", uint32(code))
	}
	return windows.UTF16ToString(fileBuf), nil
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package winmount

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessesUsing asks the Restart Manager (the API behind Windows' "file in
// use" dialogs) which processes have files open under root. It checks at most
// maxFiles files. Handles on directories, or held by the kernel, are not
// reported, so an empty result does not prove the volume is free.
func ProcessesUsing(root string, maxFiles int) ([]string, error) {
	var files []*uint16
	errStop := errors.New("stop")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries (System Volume Information) are skipped
		}
		if d.IsDir() {
			return nil
		}
		if p, err := windows.UTF16PtrFromString(path); err == nil {
			files = append(files, p)
		}
		if len(files) >= maxFiles {
			return errStop
		}
		return nil
	})
	if len(files) == 0 {
		return nil, nil
	}

	var session uint32
	var key [rmSessionKeyLen + 1]uint16
	if r, _, _ := procRmStartSession.Call(uintptr(unsafe.Pointer(&session)), 0,
		uintptr(unsafe.Pointer(&key[0]))); r != 0 {
		return nil, fmt.Errorf("RmStartSession: %w", windows.Errno(r))
	}
	defer procRmEndSession.Call(uintptr(session))

	if r, _, _ := procRmRegisterResources.Call(uintptr(session),
		uintptr(len(files)), uintptr(unsafe.Pointer(&files[0])), 0, 0, 0, 0); r != 0 {
		return nil, fmt.Errorf("RmRegisterResources: %w", windows.Errno(r))
	}

	var infos []rmProcessInfo
	for attempt := 0; attempt < 3; attempt++ {
		var needed, count, reasons uint32
		count = uint32(len(infos))
		var ptr uintptr
		if count > 0 {
			ptr = uintptr(unsafe.Pointer(&infos[0]))
		}
		r, _, _ := procRmGetList.Call(uintptr(session),
			uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&count)),
			ptr, uintptr(unsafe.Pointer(&reasons)))
		switch windows.Errno(r) {
		case 0:
			return describeProcesses(infos[:count]), nil
		case windows.ERROR_MORE_DATA:
			infos = make([]rmProcessInfo, needed)
		default:
			return nil, fmt.Errorf("RmGetList: %w", windows.Errno(r))
		}
	}
	return nil, errors.New("RmGetList: list keeps growing")
}

const (
	rmSessionKeyLen = 32
	rmMaxAppName    = 255
	rmMaxSvcName    = 63
)

// rmProcessInfo is RM_PROCESS_INFO.
type rmProcessInfo struct {
	pid             uint32
	startTime       windows.Filetime
	appName         [rmMaxAppName + 1]uint16
	serviceName     [rmMaxSvcName + 1]uint16
	applicationType uint32
	appStatus       uint32
	sessionID       uint32
	restartable     int32
}

var (
	rstrtmgr                = windows.NewLazySystemDLL("rstrtmgr.dll")
	procRmStartSession      = rstrtmgr.NewProc("RmStartSession")
	procRmRegisterResources = rstrtmgr.NewProc("RmRegisterResources")
	procRmGetList           = rstrtmgr.NewProc("RmGetList")
	procRmEndSession        = rstrtmgr.NewProc("RmEndSession")
)

func describeProcesses(infos []rmProcessInfo) []string {
	seen := map[string]bool{}
	var out []string
	for i := range infos {
		info := &infos[i]
		name := windows.UTF16ToString(info.appName[:])
		if svc := windows.UTF16ToString(info.serviceName[:]); svc != "" {
			name += " (service " + svc + ")"
		}
		if exe := processImage(info.pid); exe != "" {
			name += " [" + exe + "]"
		}
		name += fmt.Sprintf(" pid %d", info.pid)
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func processImage(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}

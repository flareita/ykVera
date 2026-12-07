// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package winmount

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")

	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

const (
	shcneDriveRemoved = 0x00000080
	shcneDriveAdd     = 0x00000100
	shcnfPathW        = 0x0005
	shcnfFlush        = 0x1000
	shcnfFlushNoWait  = 0x2000

	hwndBroadcast           = 0xffff
	wmDeviceChange          = 0x0219
	dbtDeviceRemovePending  = 0x8003
	dbtDeviceRemoveComplete = 0x8004
	dbtDevtypVolume         = 0x00000002
	smtoAbortIfHung         = 0x0002
	broadcastTimeoutMillis  = 500
)

// devBroadcastVolume is DEV_BROADCAST_VOLUME; sizeof is 20 with padding.
type devBroadcastVolume struct {
	size       uint32
	deviceType uint32
	reserved   uint32
	unitMask   uint32
	flags      uint16
	_          uint16
}

// notifyDriveRemovePending and notifyDriveRemoveComplete broadcast the same
// WM_DEVICECHANGE messages VeraCrypt sends around a dismount, so Explorer
// closes windows open on the drive and drops it from "This PC".
func notifyDriveRemovePending(driveNo int) {
	broadcastVolumeChange(dbtDeviceRemovePending, driveNo)
}

func notifyDriveRemoveComplete(driveNo int) {
	broadcastVolumeChange(dbtDeviceRemoveComplete, driveNo)
}

func broadcastVolumeChange(event uintptr, driveNo int) {
	if driveNo < 0 || driveNo > 25 {
		return
	}
	dbv := devBroadcastVolume{
		deviceType: dbtDevtypVolume,
		unitMask:   1 << uint(driveNo),
	}
	dbv.size = uint32(unsafe.Sizeof(dbv))
	var result uintptr
	procSendMessageTimeoutW.Call(
		hwndBroadcast,
		wmDeviceChange,
		event,
		uintptr(unsafe.Pointer(&dbv)),
		smtoAbortIfHung,
		broadcastTimeoutMillis,
		uintptr(unsafe.Pointer(&result)),
	)
}

func notifyDriveAdded(letter string) {
	notifyDrive(shcneDriveAdd, letter)
}

// notifyDriveRemovedSync returns once Explorer has received the event.
func notifyDriveRemovedSync(letter string) {
	notifyDriveFlags(shcneDriveRemoved, shcnfPathW|shcnfFlush, letter)
}

func notifyDrive(event uint32, letter string) {
	notifyDriveFlags(event, shcnfPathW|shcnfFlushNoWait, letter)
}

func notifyDriveFlags(event, flags uint32, letter string) {
	if letter == "" {
		return
	}
	root := letter
	if !strings.HasSuffix(root, `\`) {
		root += `\`
	}
	ptr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return
	}
	procSHChangeNotify.Call(
		uintptr(event),
		uintptr(flags),
		uintptr(unsafe.Pointer(ptr)),
		0,
	)
}

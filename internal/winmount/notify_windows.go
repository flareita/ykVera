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
)

const (
	shcneDriveRemoved = 0x00000080
	shcneDriveAdd     = 0x00000100
	shcnfPathW        = 0x0005
	shcnfFlushNoWait  = 0x2000
)

func notifyDriveAdded(letter string) {
	notifyDrive(shcneDriveAdd, letter)
}

func notifyDriveRemoved(letter string) {
	notifyDrive(shcneDriveRemoved, letter)
}

func notifyDrive(event uint32, letter string) {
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
		uintptr(shcnfPathW|shcnfFlushNoWait),
		uintptr(unsafe.Pointer(ptr)),
		0,
	)
}

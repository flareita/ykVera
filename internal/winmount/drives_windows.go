//go:build windows

package winmount

import "golang.org/x/sys/windows"

func platformUsedDrives() uint32 {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return 0
	}
	return mask
}

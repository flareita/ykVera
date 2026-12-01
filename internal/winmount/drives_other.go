//go:build !windows

package winmount

func platformUsedDrives() uint32 {
	return 0
}

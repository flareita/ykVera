//go:build !windows

package winmount

func notifyDriveAdded(string)   {}
func notifyDriveRemoved(string) {}

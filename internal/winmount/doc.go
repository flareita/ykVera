// Package winmount orchestrates a VeraCrypt mount through the Windows driver:
// read the volume salt, derive the password, pick a drive letter and call the
// driver IOCTL.
package winmount

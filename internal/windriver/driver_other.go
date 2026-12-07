// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package windriver

// EnsureLoaded is only implemented on Windows.
func EnsureLoaded(Options) (Status, error) {
	return Status{}, ErrUnsupported
}

// Query is only implemented on Windows.
func Query(string) (Status, error) {
	return Status{}, ErrUnsupported
}

// Uninstall is only implemented on Windows.
func Uninstall(string, bool) error {
	return ErrUnsupported
}

// Owned is only implemented on Windows.
func Owned() (bool, error) {
	return false, ErrUnsupported
}

// UninstallOwned is only implemented on Windows.
func UninstallOwned() error {
	return ErrUnsupported
}

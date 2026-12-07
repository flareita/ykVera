// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package winformat

import "errors"

// ErrUnsupported is returned on non-Windows platforms.
var ErrUnsupported = errors.New("winformat: Windows only")

// Volume is only implemented on Windows.
func Volume(string, string, string) error {
	return ErrUnsupported
}

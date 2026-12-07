// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package winmount

func platformUsedDrives() uint32 {
	return 0
}

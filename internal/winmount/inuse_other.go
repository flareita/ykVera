// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package winmount

// ProcessesUsing is only implemented on Windows.
func ProcessesUsing(string, int) ([]string, error) { return nil, nil }

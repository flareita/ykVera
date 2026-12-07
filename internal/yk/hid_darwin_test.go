// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

package yk

import (
	"errors"
	"strings"
	"testing"
)

func TestYKOpenPermissionError(t *testing.T) {
	raw := errors.New("hid_open_path: failed to open IOHIDDevice from mach entry: (0xE00002E2) (iokit/common) not permitted")
	err := ykOpenError(raw)
	for _, want := range []string{
		"Input Monitoring",
		"System Settings > Privacy & Security",
		"restart the terminal",
		raw.Error(),
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}

	other := errors.New("hid_open_path: device disconnected")
	if got := ykOpenError(other); strings.Contains(got.Error(), "Input Monitoring") {
		t.Errorf("unrelated error %q was reported as a permission problem", got)
	}
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package yk

import (
	"testing"
	"unsafe"
)

func TestHIDStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(hiddAttributes{}); got != 12 {
		t.Fatalf("HIDD_ATTRIBUTES is %d bytes, want 12", got)
	}
	if got := unsafe.Sizeof(hidpCaps{}); got != 64 {
		t.Fatalf("HIDP_CAPS is %d bytes, want 64", got)
	}
	if reportSize != 8 {
		t.Fatalf("report size is %d, want 8", reportSize)
	}
	if hidGUID.Data1 != 0x4d1e55b2 || hidGUID.Data4[0] != 0x88 {
		t.Fatalf("unexpected HID interface GUID: %+v", hidGUID)
	}
}

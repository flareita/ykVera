// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package yk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Start of the YubiKey OTP keyboard interface descriptor.
var otpDescriptor = []byte{0x05, 0x01, 0x09, 0x06, 0xa1, 0x01, 0x05, 0x07, 0x19, 0xe0}

// Start of the YubiKey FIDO interface descriptor (vendor page 0xF1D0).
var fidoDescriptor = []byte{0x06, 0xd0, 0xf1, 0x09, 0x01, 0xa1, 0x01, 0x09, 0x20}

func TestTopLevelUsage(t *testing.T) {
	for _, tc := range []struct {
		name        string
		desc        []byte
		page, usage uint16
	}{
		{"otp keyboard", otpDescriptor, 0x01, 0x06},
		{"fido", fidoDescriptor, 0xf1d0, 0x01},
		{"extended usage", []byte{0x0b, 0x06, 0x00, 0x01, 0x00, 0xa1, 0x01}, 0x01, 0x06},
		{"long item skipped", []byte{0xfe, 0x01, 0x00, 0xff, 0x05, 0x01, 0x09, 0x02, 0xa1, 0x01}, 0x01, 0x02},
		{"truncated", []byte{0x05}, 0, 0},
		{"empty", nil, 0, 0},
	} {
		page, usage := topLevelUsage(tc.desc)
		if page != tc.page || usage != tc.usage {
			t.Errorf("%s: got %04x:%04x, want %04x:%04x", tc.name, page, usage, tc.page, tc.usage)
		}
	}
}

func TestParseUevent(t *testing.T) {
	v, p, name, ok := parseUevent("DRIVER=hid-generic\nHID_ID=0003:00001050:00000407\nHID_NAME=Yubico YubiKey OTP+FIDO+CCID\nHID_PHYS=usb-0000:00:14.0-1/input0\n")
	if !ok || v != 0x1050 || p != 0x0407 || name != "Yubico YubiKey OTP+FIDO+CCID" {
		t.Fatalf("got %04x:%04x %q %v", v, p, name, ok)
	}
	if _, _, _, ok := parseUevent("HID_ID=garbage\n"); ok {
		t.Fatal("malformed HID_ID accepted")
	}
}

func TestEnumerateHidraw(t *testing.T) {
	root := t.TempDir()
	add := func(node, uevent string, desc []byte) {
		dir := filepath.Join(root, node, "device")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "uevent"), []byte(uevent), 0o644)
		os.WriteFile(filepath.Join(dir, "report_descriptor"), desc, 0o644)
	}
	add("hidraw1", "HID_ID=0003:00001050:00000407\nHID_NAME=Yubico YubiKey\n", fidoDescriptor)
	add("hidraw0", "HID_ID=0003:00001050:00000407\nHID_NAME=Yubico YubiKey\n", otpDescriptor)
	add("hidraw2", "HID_ID=0003:0000046d:0000c52b\nHID_NAME=Logitech\n", otpDescriptor)
	os.MkdirAll(filepath.Join(root, "other"), 0o755)

	devs, err := enumerateHidraw(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 3 {
		t.Fatalf("got %d devices, want 3: %+v", len(devs), devs)
	}
	var otp []string
	for _, d := range devs {
		if d.isOTP() {
			otp = append(otp, d.node)
		}
	}
	if len(otp) != 1 || otp[0] != "/dev/hidraw0" {
		t.Fatalf("OTP interfaces: %v", otp)
	}

	if devs, err := enumerateHidraw(filepath.Join(root, "missing")); err != nil || devs != nil {
		t.Fatalf("missing sysfs: %v %v", devs, err)
	}
}

func TestFeatureIoctlNumbers(t *testing.T) {
	// HIDIOCGFEATURE(9) and HIDIOCSFEATURE(9) as the C macros compute them.
	if got := hidiocFeature(hidiocGFeatureNr, 9); got != 0xc0094807 {
		t.Fatalf("HIDIOCGFEATURE(9) = %#x", got)
	}
	if got := hidiocFeature(hidiocSFeatureNr, 9); got != 0xc0094806 {
		t.Fatalf("HIDIOCSFEATURE(9) = %#x", got)
	}
}

// The rule shipped in platform/linux and the copy in UdevRule must not drift.
func TestUdevRuleMatchesShippedFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "platform", "linux", UdevRuleName))
	if err != nil {
		t.Fatal(err)
	}
	ruleLine := func(s string) string {
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(line, "ACTION==") {
				return line
			}
		}
		return ""
	}
	if got, want := ruleLine(UdevRule), ruleLine(string(b)); got == "" || got != want {
		t.Fatalf("UdevRule rule line %q, shipped file %q", got, want)
	}
}

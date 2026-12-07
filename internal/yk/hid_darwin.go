// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

//go:build darwin

package yk

import (
	"errors"
	"fmt"
	"strings"

	hid "github.com/sstallion/go-hid"
)

const (
	yubicoVID = 0x1050
	// The OTP application is exposed as a HID keyboard; challenge-response uses
	// feature reports on that interface.
	usagePageGenericDesktop = 0x01
	usageKeyboard           = 0x06
)

type hidTransport struct{ d *hid.Device }

func openOTP() (*hidTransport, error) {
	if err := hid.Init(); err != nil {
		return nil, err
	}
	// Non-exclusive: don't seize the keyboard interface from macOS.
	hid.SetOpenExclusive(false)

	var path string
	var count int
	err := hid.Enumerate(yubicoVID, hid.ProductIDAny, func(info *hid.DeviceInfo) error {
		if info.UsagePage == usagePageGenericDesktop && info.Usage == usageKeyboard {
			if path == "" {
				path = info.Path
			}
			count++
		}
		return nil
	})
	if err != nil {
		hid.Exit()
		return nil, err
	}
	if path == "" {
		hid.Exit()
		return nil, ErrNoKey
	}
	if count > 1 {
		hid.Exit()
		return nil, errors.New("yk: more than one YubiKey connected; plug in only the one to use")
	}
	d, err := hid.OpenPath(path)
	if err != nil {
		hid.Exit()
		return nil, ykOpenError(err)
	}
	return &hidTransport{d: d}, nil
}

// ykOpenError turns the IOKit permission failure into an actionable message.
func ykOpenError(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "not permitted") || strings.Contains(msg, "0xE00002E2") || strings.Contains(msg, "kIOReturnNotPermitted") {
		return fmt.Errorf("yk: macOS denied access to the YubiKey (Input Monitoring permission).\n"+
			"Grant it to your terminal in System Settings > Privacy & Security > Input Monitoring, then restart the terminal.\n"+
			"Underlying error: %w", err)
	}
	return fmt.Errorf("yk: open YubiKey: %w", err)
}

func (t *hidTransport) getFeature() ([reportSize]byte, error) {
	var out [reportSize]byte
	buf := make([]byte, reportSize+1) // buf[0] = report ID 0
	n, err := t.d.GetFeatureReport(buf)
	if err != nil {
		return out, err
	}
	// hidapi returns the report ID byte plus the data when the ID is 0.
	if n < reportSize {
		return out, fmt.Errorf("yk: short feature report (%d bytes)", n)
	}
	copy(out[:], buf[1:])
	return out, nil
}

func (t *hidTransport) setFeature(r [reportSize]byte) error {
	buf := append([]byte{0}, r[:]...)
	_, err := t.d.SendFeatureReport(buf)
	return err
}

func (t *hidTransport) close() {
	t.d.Close()
	hid.Exit()
}

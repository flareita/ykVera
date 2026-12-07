// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

//go:build !darwin

package yk

import "errors"

// Only macOS is wired up for now. Linux would use hidraw (or the same
// go-hid backend) with this same transport interface.

type hidTransport struct{}

func openOTP() (*hidTransport, error) {
	return nil, errors.New("yk: YubiKey access is only implemented on macOS")
}

func (*hidTransport) getFeature() ([reportSize]byte, error) { return [reportSize]byte{}, nil }
func (*hidTransport) setFeature([reportSize]byte) error     { return nil }
func (*hidTransport) close()                                {}

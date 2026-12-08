// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

//go:build !darwin && !windows && !linux

package yk

import "errors"

// macOS, Windows and Linux have their own transports.

type hidTransport struct{}

func openOTP() (*hidTransport, error) {
	return nil, errors.New("yk: YubiKey access is not implemented on this platform")
}

func (*hidTransport) getFeature() ([reportSize]byte, error) { return [reportSize]byte{}, nil }
func (*hidTransport) setFeature([reportSize]byte) error     { return nil }
func (*hidTransport) close()                                {}

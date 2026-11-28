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

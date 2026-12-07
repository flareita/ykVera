// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin

package mount

import (
	"errors"
	"os"

	"ykvera/internal/vc"
)

// Linux support would map the volume with dm-crypt (libcryptsetup's TCRYPT
// mode) instead of FUSE + hdiutil; not implemented yet.

var errUnsupported = errors.New("mounting is only implemented on macOS")

type AttachOptions struct {
	NoMount    bool
	MountPoint string
}

type Session struct {
	Dev      string
	Entities []Entity
}

func Start(*vc.Volume, AttachOptions) (*Session, error) { return nil, errUnsupported }
func Detach(string, bool) error                         { return errUnsupported }

func (*Session) MountPoints() []string       { return nil }
func (*Session) FuseDir() string             { return "" }
func (*Session) Signals() <-chan os.Signal   { return nil }
func (*Session) Attached() bool              { return false }
func (*Session) Close(bool) error            { return errUnsupported }
func (*Session) Format(string, string) error { return errUnsupported }

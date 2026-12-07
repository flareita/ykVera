// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin

package ccxts

import "errors"

const SectorSize = 512

var errUnavailable = errors.New("CommonCrypto is only available on macOS")

type Cipher struct{}

func New([]byte) (*Cipher, error)                   { return nil, errUnavailable }
func (*Cipher) EncryptSectors([]byte, uint64) error { return errUnavailable }
func (*Cipher) DecryptSectors([]byte, uint64) error { return errUnavailable }
func (*Cipher) Close()                              {}
func SelfTest() error                               { return errUnavailable }

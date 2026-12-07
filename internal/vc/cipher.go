// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package vc

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"strings"
	"time"

	"github.com/go-encryptions/serpent"
	"github.com/go-encryptions/xts"
	"golang.org/x/crypto/twofish" //nolint:staticcheck // legacy cipher, kept for VeraCrypt compatibility
)

// Cipher is a VeraCrypt single (non-cascade) cipher in XTS mode.
type Cipher int

const (
	AES Cipher = iota
	Serpent
	Twofish
)

// Ciphers lists the supported ciphers in the order headers are tried,
// fastest first, like VeraCrypt's own trial order starts with AES.
var Ciphers = []Cipher{AES, Serpent, Twofish}

// xtsKeySize is the key length of every supported cipher in XTS mode:
// a 256-bit data key followed by a 256-bit tweak key.
const xtsKeySize = 64

func (c Cipher) String() string {
	switch c {
	case AES:
		return "aes"
	case Serpent:
		return "serpent"
	case Twofish:
		return "twofish"
	}
	return fmt.Sprintf("cipher(%d)", int(c))
}

// ParseCipher accepts "aes", "serpent" or "twofish" (case-insensitive).
func ParseCipher(s string) (Cipher, error) {
	for _, c := range Ciphers {
		if strings.EqualFold(s, c.String()) {
			return c, nil
		}
	}
	return 0, fmt.Errorf("unknown cipher %q (aes, serpent, twofish)", s)
}

func (c Cipher) block() (func([]byte) (cipher.Block, error), error) {
	switch c {
	case AES:
		return aes.NewCipher, nil
	case Serpent:
		return serpent.NewCipher, nil
	case Twofish:
		return func(k []byte) (cipher.Block, error) { return twofish.NewCipher(k) }, nil
	}
	return nil, fmt.Errorf("vc: unsupported cipher %v", c)
}

// xts builds the XTS cipher from a 64-byte key (data key ‖ tweak key).
func (c Cipher) xts(key []byte) (*xts.Cipher, error) {
	if len(key) < xtsKeySize {
		return nil, fmt.Errorf("vc: %v-XTS needs a %d-byte key", c, xtsKeySize)
	}
	nb, err := c.block()
	if err != nil {
		return nil, err
	}
	return xts.NewCipher(nb, key[:xtsKeySize])
}

// Throughput measures single-core XTS encryption speed of c in bytes per
// second, sector by sector as the volume does it, for roughly d.
func Throughput(c Cipher, d time.Duration) (float64, error) {
	key := make([]byte, xtsKeySize)
	for i := range key {
		key[i] = byte(i)
	}
	x, err := c.xts(key)
	if err != nil {
		return 0, err
	}
	buf := make([]byte, 1<<20)
	var n int64
	start := time.Now()
	for time.Since(start) < d {
		for i := 0; i < len(buf); i += SectorSize {
			s := buf[i : i+SectorSize]
			x.Encrypt(s, s, uint64(n/SectorSize)+uint64(i/SectorSize))
		}
		n += int64(len(buf))
	}
	return float64(n) / time.Since(start).Seconds(), nil
}

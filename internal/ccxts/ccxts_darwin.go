// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

// Package ccxts is AES-256-XTS through Apple's CommonCrypto, which uses the
// hardware-optimised corecrypto implementation. It is used by `ykvera bench`
// to compare CommonCrypto with the portable golang.org/x/crypto/xts reference;
// SelfTest checks that it produces byte-identical (VeraCrypt-compatible) output
// before it could ever be used for volumes.
package ccxts

/*
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <CommonCrypto/CommonCryptor.h>

// kCCModeXTS is private and no longer declared in recent SDK headers. Its
// historical value is 8 (11 is kCCModeGCM); SelfTest reports whether the
// runtime still implements it.
#ifndef kCCModeXTS
#define kCCModeXTS 8
#endif

// XTS is a tweaked mode: the public CCCryptorReset/CCCryptorUpdate path does
// not support it (Reset only handles CBC since macOS 10.13). These SPI calls
// take the tweak for one data unit and are what CommonCrypto itself uses for
// XTS. They are weak imports so the binary still loads if Apple removes them;
// ccxts_sectors then reports kCCUnimplemented.
extern CCCryptorStatus CCCryptorEncryptDataBlock(CCCryptorRef cryptorRef,
	const void *iv, const void *dataIn, size_t dataInLength, void *dataOut)
	__attribute__((weak_import));
extern CCCryptorStatus CCCryptorDecryptDataBlock(CCCryptorRef cryptorRef,
	const void *iv, const void *dataIn, size_t dataInLength, void *dataOut)
	__attribute__((weak_import));

static int ccxts_new(CCOperation op, const void *key1, const void *key2, CCCryptorRef *ref) {
	uint8_t iv[16] = {0};
	return CCCryptorCreateWithMode(op, kCCModeXTS, kCCAlgorithmAES, ccNoPadding,
		iv, key1, 32, key2, 32, 0, 0, ref);
}

// Processes n bytes in place as consecutive sectors of secsize bytes. The XTS
// tweak of each sector is its data unit number, 128-bit little-endian
// (IEEE 1619, as VeraCrypt uses it).
static int ccxts_sectors(CCCryptorRef ref, int op, uint8_t *buf, size_t n, uint64_t unit, size_t secsize) {
	CCCryptorStatus (*fn)(CCCryptorRef, const void *, const void *, size_t, void *);
	fn = (op == kCCEncrypt) ? CCCryptorEncryptDataBlock : CCCryptorDecryptDataBlock;
	if (fn == NULL) return kCCUnimplemented;
	uint8_t iv[16];
	for (size_t off = 0; off < n; off += secsize, unit++) {
		memset(iv, 0, sizeof iv);
		for (int i = 0; i < 8; i++) iv[i] = (uint8_t)(unit >> (8 * i));
		CCCryptorStatus st = fn(ref, iv, buf + off, secsize, buf + off);
		if (st != kCCSuccess) return st;
	}
	return 0;
}
*/
import "C"

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/crypto/xts"
)

// SectorSize is the data unit size used by the helpers (VeraCrypt's).
const SectorSize = 512

// ErrUnsupported reports that this macOS build no longer exports the
// CommonCrypto XTS SPI.
var ErrUnsupported = errors.New("ccxts: CommonCrypto XTS is not available on this macOS")

// Cipher is one AES-256-XTS key. It is not safe for concurrent use.
type Cipher struct {
	enc, dec C.CCCryptorRef
}

// New takes a 64-byte key: data key ‖ tweak key.
func New(key []byte) (*Cipher, error) {
	if len(key) != 64 {
		return nil, errors.New("ccxts: key must be 64 bytes")
	}
	k1 := C.CBytes(key[:32])
	k2 := C.CBytes(key[32:])
	defer func() {
		C.memset(k1, 0, 32)
		C.memset(k2, 0, 32)
		C.free(k1)
		C.free(k2)
	}()
	c := &Cipher{}
	if st := C.ccxts_new(C.CCOperation(C.kCCEncrypt), k1, k2, &c.enc); st != 0 {
		if st == C.kCCUnimplemented {
			return nil, ErrUnsupported
		}
		return nil, fmt.Errorf("ccxts: CCCryptorCreateWithMode(XTS) failed: %d", int(st))
	}
	if st := C.ccxts_new(C.CCOperation(C.kCCDecrypt), k1, k2, &c.dec); st != 0 {
		C.CCCryptorRelease(c.enc)
		if st == C.kCCUnimplemented {
			return nil, ErrUnsupported
		}
		return nil, fmt.Errorf("ccxts: CCCryptorCreateWithMode(XTS) failed: %d", int(st))
	}
	return c, nil
}

func run(ref C.CCCryptorRef, op C.int, buf []byte, unit uint64) error {
	if len(buf) == 0 {
		return nil
	}
	if len(buf)%SectorSize != 0 {
		return errors.New("ccxts: buffer is not a whole number of sectors")
	}
	st := C.ccxts_sectors(ref, op, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)),
		C.uint64_t(unit), SectorSize)
	if st == C.kCCUnimplemented {
		return ErrUnsupported
	}
	if st != 0 {
		return fmt.Errorf("ccxts: CommonCrypto error %d", int(st))
	}
	return nil
}

// EncryptSectors encrypts whole sectors in place; the first has data unit number unit.
func (c *Cipher) EncryptSectors(buf []byte, unit uint64) error {
	return run(c.enc, C.int(C.kCCEncrypt), buf, unit)
}

// DecryptSectors decrypts whole sectors in place.
func (c *Cipher) DecryptSectors(buf []byte, unit uint64) error {
	return run(c.dec, C.int(C.kCCDecrypt), buf, unit)
}

// Close releases the CommonCrypto contexts (which hold the key).
func (c *Cipher) Close() {
	C.CCCryptorRelease(c.enc)
	C.CCCryptorRelease(c.dec)
}

// SelfTest checks CommonCrypto against golang.org/x/crypto/xts (already
// verified against a real VeraCrypt volume) on random keys, data and sector
// numbers, in both directions.
func SelfTest() error {
	for round := 0; round < 4; round++ {
		key := make([]byte, 64)
		rand.Read(key)
		ref, err := xts.NewCipher(aes.NewCipher, key)
		if err != nil {
			return err
		}
		c, err := New(key)
		if err != nil {
			return err
		}
		plain := make([]byte, 8*SectorSize)
		rand.Read(plain)
		var u [8]byte
		rand.Read(u[:])
		unit := uint64(u[0]) | uint64(u[1])<<8 | uint64(u[2])<<16 | uint64(u[7])<<56

		want := make([]byte, len(plain))
		for i := 0; i < len(plain); i += SectorSize {
			ref.Encrypt(want[i:i+SectorSize], plain[i:i+SectorSize], unit+uint64(i/SectorSize))
		}
		got := append([]byte(nil), plain...)
		if err := c.EncryptSectors(got, unit); err != nil {
			c.Close()
			return err
		}
		if !bytes.Equal(got, want) {
			c.Close()
			return errors.New("ccxts: CommonCrypto XTS output differs from VeraCrypt-compatible XTS")
		}
		if err := c.DecryptSectors(got, unit); err != nil {
			c.Close()
			return err
		}
		c.Close()
		if !bytes.Equal(got, plain) {
			return errors.New("ccxts: CommonCrypto XTS decrypt does not round-trip")
		}
	}
	return nil
}

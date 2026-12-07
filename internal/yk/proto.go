// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

// Package yk talks to the YubiKey OTP application to run HMAC-SHA1
// challenge-response (the same mechanism KeePassXC uses), and turns the
// response into a VeraCrypt password.
//
// Wire protocol (from Yubico's ykpers, ykcore.c): a 70-byte frame
// {payload[64], slot, crc16 LE, filler[3]} is written as up to ten 8-byte HID
// feature reports, each carrying 7 data bytes and a status byte
// (0x80 | sequence). The response is read back 7 bytes per feature report while
// the RESP_PENDING flag is set; it is 20 bytes of HMAC + 2 bytes of CRC.
package yk

import (
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const (
	reportSize = 8
	dataPerRep = reportSize - 1
	payloadLen = 64
	frameLen   = payloadLen + 1 + 2 + 3 // 70

	slotWriteFlag   = 0x80
	respPendingFlag = 0x40
	respTimeoutWait = 0x20 // key is waiting for a touch
	sequenceMask    = 0x1f
	dummyReport     = 0x8f // resets the key's response state

	cmdChalHMAC1 = 0x30
	cmdChalHMAC2 = 0x38

	hmacLen     = 20
	crcOKResult = 0xf0b8 // CRC16 residual over data+crc

	writeTimeout = 1150 * time.Millisecond
	respTimeout  = 1500 * time.Millisecond
	touchTimeout = 20 * time.Second // the key itself gives up after ~15 s
)

// ErrNoKey is returned when no YubiKey OTP interface is found.
var ErrNoKey = errors.New("yk: no YubiKey found (OTP interface must be enabled)")

// ErrTimeout usually means the slot is not configured for HMAC-SHA1
// challenge-response, or the touch was not given in time.
var ErrTimeout = errors.New("yk: timed out waiting for the YubiKey (slot not configured for HMAC-SHA1 challenge-response, or no touch)")

// transport is one open YubiKey OTP HID interface.
type transport interface {
	getFeature() ([reportSize]byte, error)
	setFeature([reportSize]byte) error
}

func crc16(b []byte) uint16 {
	crc := uint16(0xffff)
	for _, x := range b {
		crc ^= uint16(x)
		for i := 0; i < 8; i++ {
			j := crc & 1
			crc >>= 1
			if j != 0 {
				crc ^= 0x8408
			}
		}
	}
	return crc
}

func buildFrame(cmd byte, challenge []byte) [frameLen]byte {
	var f [frameLen]byte
	copy(f[:payloadLen], challenge)
	f[payloadLen] = cmd
	binary.LittleEndian.PutUint16(f[payloadLen+1:], crc16(f[:payloadLen]))
	return f
}

type clock struct {
	now   func() time.Time
	sleep func(time.Duration)
}

var realClock = clock{now: time.Now, sleep: time.Sleep}

func waitWritable(t transport, c clock) error {
	deadline := c.now().Add(writeTimeout)
	for {
		r, err := t.getFeature()
		if err != nil {
			return err
		}
		if r[7]&slotWriteFlag == 0 {
			return nil
		}
		if c.now().After(deadline) {
			return errors.New("yk: key stayed busy")
		}
		c.sleep(10 * time.Millisecond)
	}
}

func writeFrame(t transport, f [frameLen]byte, c clock) error {
	seq := byte(0)
	for off := 0; off < frameLen; off += dataPerRep {
		chunk := f[off : off+dataPerRep]
		last := off+dataPerRep >= frameLen
		if seq != 0 && !last && allZero(chunk) {
			seq++ // the key fills skipped all-zero chunks itself
			continue
		}
		var r [reportSize]byte
		copy(r[:], chunk)
		r[7] = slotWriteFlag | seq
		if err := waitWritable(t, c); err != nil {
			return err
		}
		if err := t.setFeature(r); err != nil {
			return err
		}
		seq++
	}
	return nil
}

func allZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

func readResponse(t transport, want int, onTouch func(), c clock) ([]byte, error) {
	start := c.now()
	deadline := start.Add(respTimeout)
	touched := false
	var buf []byte
	for {
		r, err := t.getFeature()
		if err != nil {
			return nil, err
		}
		st := r[7]
		switch {
		case st&respPendingFlag != 0:
			if len(buf) > 0 && st&sequenceMask == 0 {
				return nil, errors.New("yk: short response")
			}
			buf = append(buf, r[:dataPerRep]...)
			if len(buf) >= want {
				_ = t.setFeature([reportSize]byte{7: dummyReport})
				return buf[:want], nil
			}
			continue
		case len(buf) > 0:
			return nil, errors.New("yk: response interrupted")
		case st&respTimeoutWait != 0 && !touched:
			touched = true
			deadline = start.Add(touchTimeout)
			if onTouch != nil {
				onTouch()
			}
		}
		if c.now().After(deadline) {
			_ = t.setFeature([reportSize]byte{7: dummyReport})
			return nil, ErrTimeout
		}
		c.sleep(20 * time.Millisecond)
	}
}

func challengeResponse(t transport, slot int, challenge []byte, onTouch func(), c clock) ([]byte, error) {
	if len(challenge) == 0 || len(challenge) > payloadLen {
		return nil, fmt.Errorf("yk: challenge must be 1..%d bytes", payloadLen)
	}
	var cmd byte
	switch slot {
	case 1:
		cmd = cmdChalHMAC1
	case 2:
		cmd = cmdChalHMAC2
	default:
		return nil, fmt.Errorf("yk: slot must be 1 or 2, got %d", slot)
	}
	if err := writeFrame(t, buildFrame(cmd, challenge), c); err != nil {
		return nil, err
	}
	resp, err := readResponse(t, hmacLen+2, onTouch, c)
	if err != nil {
		return nil, err
	}
	if crc16(resp) != crcOKResult {
		return nil, errors.New("yk: response CRC mismatch")
	}
	return resp[:hmacLen], nil
}

// ChallengeResponse sends challenge (up to 64 bytes) to the HMAC-SHA1 slot
// (1 or 2) of the first YubiKey found and returns the 20-byte HMAC.
// onTouch is called once if the slot requires a touch.
//
// A 64-byte challenge works with both fixed-64 and variable-length
// ("HMAC_LT64", ykman's default) slot configurations, but the two give
// different responses, so keep the configuration identical on backup keys.
func ChallengeResponse(slot int, challenge []byte, onTouch func()) ([]byte, error) {
	t, err := openOTP()
	if err != nil {
		return nil, err
	}
	defer t.close()
	return challengeResponse(t, slot, challenge, onTouch, realClock)
}

// Present reports whether a YubiKey OTP interface is available.
func Present() bool {
	t, err := openOTP()
	if err != nil {
		return false
	}
	t.close()
	return true
}

// PassphraseIterations is the PBKDF2-HMAC-SHA512 iteration count used to
// derive the password of a volume with a passphrase.
const PassphraseIterations = 500000

// passphraseSaltPrefix labels the derivation, so the same response and
// passphrase never give the same output in another context. It is part of
// the password format: changing it makes every volume with a passphrase
// unopenable.
const passphraseSaltPrefix = "ykvera-v2"

// Password turns a challenge-response result into the VeraCrypt password.
//
// Without a passphrase it is the lowercase hex of the 20-byte response (40
// ASCII characters). With a passphrase it is
//
//	hex(PBKDF2-HMAC-SHA512(passphrase, "ykvera-v2" || response, 500000, 32))
//
// (64 ASCII characters), so the password that show-password prints does not
// contain the passphrase, and recovering the passphrase from it needs the
// YubiKey response and a slow guess per candidate. Typing this password into
// stock VeraCrypt opens the volume.
func Password(response []byte, passphrase []byte) []byte {
	if len(passphrase) == 0 {
		pw := make([]byte, hex.EncodedLen(len(response)))
		hex.Encode(pw, response)
		return pw
	}
	salt := make([]byte, 0, len(passphraseSaltPrefix)+len(response))
	salt = append(append(salt, passphraseSaltPrefix...), response...)
	key := pbkdf2.Key(passphrase, salt, PassphraseIterations, 32, sha512.New)
	clear(salt)
	pw := make([]byte, hex.EncodedLen(len(key)))
	hex.Encode(pw, key)
	clear(key)
	return pw
}

// LegacyPassword is the password of volumes created by ykvera 1.0.x: the hex
// response followed by the passphrase in clear. It is only used to open such
// volumes so that change-password can move them to Password.
func LegacyPassword(response []byte, passphrase []byte) []byte {
	pw := make([]byte, hex.EncodedLen(len(response)), hex.EncodedLen(len(response))+len(passphrase))
	hex.Encode(pw, response)
	return append(pw, passphrase...)
}

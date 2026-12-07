// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package yk

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

// fakeKey simulates the OTP HID interface of a YubiKey whose slot 2 holds an
// HMAC-SHA1 secret in fixed 64-byte challenge mode.
type fakeKey struct {
	t          *testing.T
	secret     []byte
	frame      [frameLen]byte
	lastSeq    int
	touchPolls int // status polls reporting "waiting for touch" before answering
	resp       []byte
	respSeq    int
	writes     int
}

func (k *fakeKey) getFeature() ([reportSize]byte, error) {
	var r [reportSize]byte
	switch {
	case k.resp != nil && k.touchPolls > 0:
		k.touchPolls--
		r[7] = respTimeoutWait
	case k.resp != nil:
		off := k.respSeq * dataPerRep
		if off < len(k.resp) {
			copy(r[:dataPerRep], k.resp[off:])
		}
		r[7] = respPendingFlag | byte(k.respSeq&sequenceMask)
		k.respSeq++
	}
	return r, nil
}

func (k *fakeKey) setFeature(r [reportSize]byte) error {
	k.writes++
	if r[7] == dummyReport {
		k.resp = nil
		return nil
	}
	if r[7]&slotWriteFlag == 0 {
		k.t.Fatalf("write without SLOT_WRITE flag: % x", r)
	}
	seq := int(r[7] & sequenceMask)
	if seq <= k.lastSeq && !(seq == 0 && k.lastSeq == -1) {
		k.t.Fatalf("sequence went backwards: %d after %d", seq, k.lastSeq)
	}
	k.lastSeq = seq
	copy(k.frame[seq*dataPerRep:], r[:dataPerRep])
	if (seq+1)*dataPerRep >= frameLen { // last chunk: process
		if got, want := binary.LittleEndian.Uint16(k.frame[payloadLen+1:]), crc16(k.frame[:payloadLen]); got != want {
			k.t.Fatalf("frame CRC %04x, want %04x", got, want)
		}
		if k.frame[payloadLen] != cmdChalHMAC2 {
			k.t.Fatalf("cmd %02x, want slot-2 HMAC", k.frame[payloadLen])
		}
		m := hmac.New(sha1.New, k.secret)
		m.Write(k.frame[:payloadLen])
		h := m.Sum(nil)
		c := ^crc16(h)
		k.resp = append(h, byte(c), byte(c>>8))
		k.respSeq = 0
	}
	return nil
}

func fakeClock() clock {
	var t time.Time
	return clock{now: func() time.Time { return t }, sleep: func(d time.Duration) { t = t.Add(d) }}
}

func TestChallengeResponse(t *testing.T) {
	for _, touch := range []int{0, 5} {
		k := &fakeKey{t: t, secret: []byte("0123456789abcdefghij"), lastSeq: -1, touchPolls: touch}
		chal := make([]byte, 64)
		rand.Read(chal)
		chal[20] = 0 // make some 7-byte chunks all-zero so skipping is exercised
		for i := 7; i < 21; i++ {
			chal[i] = 0
		}
		touched := false
		got, err := challengeResponse(k, 2, chal, func() { touched = true }, fakeClock())
		if err != nil {
			t.Fatal(err)
		}
		m := hmac.New(sha1.New, k.secret)
		m.Write(chal)
		if !bytes.Equal(got, m.Sum(nil)) {
			t.Fatalf("response mismatch")
		}
		if touched != (touch > 0) {
			t.Fatalf("touch callback = %v with %d touch polls", touched, touch)
		}
		if k.resp != nil {
			t.Fatal("response state not reset with dummy report")
		}
		if k.writes >= 11 {
			t.Fatalf("%d writes; all-zero chunks were not skipped", k.writes)
		}
	}
}

func TestUnconfiguredSlotTimesOut(t *testing.T) {
	k := &silentKey{}
	_, err := challengeResponse(k, 2, make([]byte, 64), nil, fakeClock())
	if err != ErrTimeout {
		t.Fatalf("got %v, want ErrTimeout", err)
	}
}

type silentKey struct{}

func (silentKey) getFeature() ([reportSize]byte, error) { return [reportSize]byte{}, nil }
func (silentKey) setFeature([reportSize]byte) error     { return nil }

func TestPassword(t *testing.T) {
	resp := []byte{0xde, 0xad, 0xbe, 0xef}
	// Reference value for these inputs, from an independent PBKDF2-HMAC-SHA512
	// implementation.
	const want = "a49f2aa1f17e21c588ff3f724b7ab369ee4ff40a10a63960ea8fcef7e833a86d"
	got := string(Password(resp, []byte("pin")))
	if got != want {
		t.Fatalf("Password = %s, want %s", got, want)
	}
	if strings.Contains(got, "pin") {
		t.Fatal("password contains the passphrase")
	}
}

func TestPasswordWithoutPassphrase(t *testing.T) {
	if got := string(Password([]byte{0xde, 0xad, 0xbe, 0xef}, nil)); got != "deadbeef" {
		t.Fatal(got)
	}
}

func TestLegacyPassword(t *testing.T) {
	got := string(LegacyPassword([]byte{0xde, 0xad, 0xbe, 0xef}, []byte("pin")))
	if got != "deadbeefpin" {
		t.Fatal(got)
	}
}

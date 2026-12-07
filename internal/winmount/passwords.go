// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winmount

import (
	"sync"

	"ykvera/internal/yk"
)

// PassphraseUnlocker derives both password formats from one YubiKey response
// per salt. The caller owns Phrase and must clear it.
type PassphraseUnlocker struct {
	slot    int
	phrase  []byte
	onTouch func()

	mu    sync.Mutex
	resps map[string][]byte
}

// NewPassphraseUnlocker creates an unlocker for slot and phrase.
func NewPassphraseUnlocker(slot int, phrase []byte, onTouch func()) *PassphraseUnlocker {
	return &PassphraseUnlocker{
		slot:    slot,
		phrase:  phrase,
		onTouch: onTouch,
		resps:   map[string][]byte{},
	}
}

// V2 returns the current password format.
func (u *PassphraseUnlocker) V2(salt []byte) ([]byte, error) {
	response, err := u.response(salt)
	if err != nil {
		return nil, err
	}
	return yk.Password(response, u.phrase), nil
}

// V1 returns the legacy password format.
func (u *PassphraseUnlocker) V1(salt []byte) ([]byte, error) {
	response, err := u.response(salt)
	if err != nil {
		return nil, err
	}
	return yk.LegacyPassword(response, u.phrase), nil
}

func (u *PassphraseUnlocker) response(salt []byte) ([]byte, error) {
	key := string(salt)
	u.mu.Lock()
	defer u.mu.Unlock()
	if response, ok := u.resps[key]; ok {
		return append([]byte(nil), response...), nil
	}
	response, err := yk.ChallengeResponse(u.slot, salt, u.onTouch)
	if err != nil {
		return nil, err
	}
	u.resps[key] = response
	return append([]byte(nil), response...), nil
}

// Close forgets the cached YubiKey responses.
func (u *PassphraseUnlocker) Close() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, response := range u.resps {
		clear(response)
	}
	clear(u.resps)
}

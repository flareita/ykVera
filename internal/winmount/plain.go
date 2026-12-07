// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winmount

import (
	"errors"
	"fmt"

	"ykvera/internal/vc"
	"ykvera/internal/winioctl"
)

// WeakPasswordSize is the length below which VeraCrypt warns about a password.
const WeakPasswordSize = 20

// CheckPlainPassword applies VeraCrypt's limits to a typed password, used
// instead of the YubiKey (stock VeraCrypt volumes, recovery, release).
func CheckPlainPassword(pw []byte) error {
	if len(pw) == 0 {
		return errors.New("the VeraCrypt password is empty")
	}
	if len(pw) > vc.MaxPasswordSize {
		return fmt.Errorf("the VeraCrypt password is longer than %d bytes", vc.MaxPasswordSize)
	}
	return nil
}

// ReadPlainPassword asks for a typed VeraCrypt password through read, twice
// if confirm is set. The caller must clear the result.
func ReadPlainPassword(prompt string, confirm bool, read func(prompt string) ([]byte, error)) ([]byte, error) {
	pw, err := read(prompt + ": ")
	if err != nil {
		return nil, err
	}
	if err := CheckPlainPassword(pw); err != nil {
		clear(pw)
		return nil, err
	}
	if confirm {
		again, err := read("Repeat " + lowerFirst(prompt) + ": ")
		if err != nil {
			clear(pw)
			return nil, err
		}
		match := string(again) == string(pw)
		clear(again)
		if !match {
			clear(pw)
			return nil, errors.New("passwords do not match")
		}
	}
	return pw, nil
}

func lowerFirst(s string) string {
	if s == "" || s[0] < 'A' || s[0] > 'Z' {
		return s
	}
	return string(s[0]+('a'-'A')) + s[1:]
}

// IsWrongPassword reports whether err means the password did not open the
// volume, from the header code (vc) or from the driver (winioctl).
func IsWrongPassword(err error) bool {
	return errors.Is(err, vc.ErrBadHeader) || errors.Is(err, winioctl.ErrWrongPassword)
}

// NoYubiKeyHint explains a rejected typed password: the volume may need the key.
func NoYubiKeyHint(err error) error {
	if IsWrongPassword(err) {
		return fmt.Errorf("%w; it was tried as a plain VeraCrypt password: if the volume uses a YubiKey, unlock it with the YubiKey instead", err)
	}
	return err
}

// YubiKeyHint adds hint to an error from an unlock with the YubiKey when the
// header did not decrypt: the volume may still use a typed VeraCrypt password.
// The GUI passes the step that would open it, as the macOS app does.
func YubiKeyHint(err error, hint string) error {
	if hint != "" && IsWrongPassword(err) {
		return fmt.Errorf("%w. %s", err, hint)
	}
	return err
}

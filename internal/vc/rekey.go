// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package vc

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
)

// MaxPasswordSize is the maximum VeraCrypt password length in UTF-8 bytes.
const MaxPasswordSize = 128

// MaxPIM is VeraCrypt's maximum PIM for non-system volumes (MAX_PIM_VALUE).
const MaxPIM = 2147468

// Rekey re-encrypts the primary and backup volume headers with a fresh random
// salt and a password produced by newPass, without touching the encrypted data.
// It is used to change the passphrase/PIM or to adopt an existing volume.
// A TrueCrypt volume is converted to VeraCrypt on the way.
//
// oldPass is called once per distinct header salt (normally once) and newPass
// once with the new salt. The caller must ensure the volume is not mounted.
func Rekey(path string, oldPIM int, oldPass PasswordFunc, newPIM int, newPass PasswordFunc) error {
	return rewriteHeaders(path, oldPIM, oldPass, newPIM, newPass, true)
}

// ReencryptHeaders re-encrypts the primary and backup headers with the
// password newPass returns for the current salt. The salt, the PIM, the master
// key and the data do not change. ykvera uses it to change the password
// format: the same salt gives the same YubiKey response, so the key is not
// asked again. The caller must ensure the volume is not mounted.
func ReencryptHeaders(path string, pim int, oldPass, newPass PasswordFunc) error {
	return rewriteHeaders(path, pim, oldPass, pim, newPass, false)
}

func rewriteHeaders(path string, oldPIM int, oldPass PasswordFunc, newPIM int, newPass PasswordFunc, newSalt bool) error {
	if oldPIM < 0 || oldPIM > MaxPIM {
		return fmt.Errorf("vc: PIM must be between 0 and %d", MaxPIM)
	}
	if newPIM < 0 || newPIM > MaxPIM {
		return fmt.Errorf("vc: new PIM must be between 0 and %d", MaxPIM)
	}

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() < 2*HeaderGroupSize+SectorSize {
		return errors.New("vc: file too small to be a VeraCrypt volume")
	}

	// Ask for each distinct salt's password once: the primary and backup
	// headers normally share the same salt, and the YubiKey may need a touch.
	keys := map[string]*headerKeys{}
	defer func() {
		for _, k := range keys {
			k.clear()
		}
	}()

	type validHeader struct {
		h *Header
	}
	var valid []validHeader

	for _, off := range []int64{0, fi.Size() - HeaderGroupSize} {
		raw := make([]byte, HeaderSize)
		if _, err := f.ReadAt(raw, off); err != nil {
			return err
		}
		salt := Salt(raw)
		k, ok := keys[string(salt)]
		if !ok {
			pw, err := oldPass(salt)
			if err != nil {
				return err
			}
			k = newHeaderKeys(pw, salt, oldPIM)
			clear(pw)
			keys[string(salt)] = k
		}
		h, err := k.unlock(raw)
		if err != nil {
			if errors.Is(err, ErrBadHeader) {
				continue
			}
			return err
		}
		valid = append(valid, validHeader{h: h})
	}

	if len(valid) == 0 {
		return ErrBadHeader
	}

	h := valid[0].h
	if len(valid) == 2 {
		a, b := valid[0].h, valid[1].h
		defer clear(b.MasterKey[:])
		if !bytes.Equal(a.MasterKey[:], b.MasterKey[:]) ||
			a.VolumeSize != b.VolumeSize ||
			a.EncAreaStart != b.EncAreaStart ||
			a.EncAreaSize != b.EncAreaSize ||
			a.Cipher != b.Cipher ||
			a.TrueCrypt != b.TrueCrypt {
			return errors.New("vc: primary and backup headers disagree")
		}
	}
	defer clear(h.MasterKey[:])
	h.ToVeraCrypt()

	if newSalt {
		if _, err := rand.Read(h.Salt[:]); err != nil {
			return err
		}
	}
	npw, err := newPass(h.Salt[:])
	if err != nil {
		return err
	}
	if len(npw) == 0 || len(npw) > MaxPasswordSize {
		clear(npw)
		return fmt.Errorf("vc: the new password must be 1..%d bytes, got %d", MaxPasswordSize, len(npw))
	}
	nkey := HeaderKey(npw, h.Salt[:], newPIM)
	clear(npw)
	defer clear(nkey)

	raw, err := EncryptHeader(h, nkey)
	if err != nil {
		return err
	}

	// Backup first. If the process stops between the two writes, the primary
	// still opens with the old password.
	if _, err := f.WriteAt(raw, fi.Size()-HeaderGroupSize); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if _, err := f.WriteAt(raw, 0); err != nil {
		return err
	}
	return f.Sync()
}

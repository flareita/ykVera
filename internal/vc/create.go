// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package vc

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
)

// MinDataSize is the smallest data area Create accepts.
const MinDataSize = 1 << 20

// CreateOptions control volume creation.
type CreateOptions struct {
	Size int64 // total file size in bytes; rounded down to a multiple of SectorSize
	PIM  int
	// Cipher encrypts the volume; the zero value is AES.
	Cipher Cipher
	// Quick skips filling the data area with encrypted zeros. Faster, but the
	// unused part of the volume stays as zeros on disk, so an observer can tell how
	// much of it has been written.
	Quick bool
	// Progress, if set, is called during the fill with bytes done and total.
	Progress func(done, total int64)
}

// Create writes a new, unformatted VeraCrypt volume to path (which must not exist).
// The primary and backup headers share one salt, so a salt-derived password (the
// YubiKey response) opens either header. pass is called exactly once.
func Create(path string, opt CreateOptions, pass PasswordFunc) (err error) {
	total := opt.Size &^ (SectorSize - 1)
	dataSize := total - 2*HeaderGroupSize
	if dataSize < MinDataSize {
		return fmt.Errorf("vc: volume too small: need at least %d bytes", 2*HeaderGroupSize+MinDataSize)
	}

	h := &Header{
		Version:      headerVersion,
		MinProgVer:   minProgramVersion,
		VolumeSize:   uint64(dataSize),
		EncAreaStart: DataOffset,
		EncAreaSize:  uint64(dataSize),
		SectorSize:   SectorSize,
		Cipher:       opt.Cipher,
	}
	defer clear(h.MasterKey[:])
	if _, err := rand.Read(h.Salt[:]); err != nil {
		return err
	}
	if _, err := rand.Read(h.MasterKey[:]); err != nil {
		return err
	}

	pw, err := pass(h.Salt[:])
	if err != nil {
		return err
	}
	key := HeaderKey(pw, h.Salt[:], opt.PIM)
	clear(pw)
	raw, err := EncryptHeader(h, key)
	clear(key)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("vc: refusing to overwrite existing file %q", path)
		}
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	if err := f.Truncate(total); err != nil {
		return err
	}

	// Header groups: header in the first 512 bytes, random data in the rest
	// (that is where a hidden volume header would live).
	group := make([]byte, HeaderGroupSize)
	for _, off := range []int64{0, total - HeaderGroupSize} {
		if _, err := rand.Read(group); err != nil {
			return err
		}
		copy(group, raw)
		if _, err := f.WriteAt(group, off); err != nil {
			return err
		}
	}

	if !opt.Quick {
		if err := fillEncryptedZeros(f, h, opt.Progress); err != nil {
			return err
		}
	}
	return f.Sync()
}

// fillEncryptedZeros writes zero sectors encrypted under the volume's master
// key over the data area, as a VeraCrypt full format does.
func fillEncryptedZeros(w io.WriterAt, h *Header, progress func(done, total int64)) error {
	c, err := h.Cipher.xts(h.MasterKey[:])
	if err != nil {
		return err
	}
	const chunk = 4 << 20
	start, size := int64(h.EncAreaStart), int64(h.EncAreaSize)
	zero := make([]byte, SectorSize)
	buf := make([]byte, chunk)
	for done := int64(0); done < size; {
		n := min(int64(chunk), size-done)
		for i := int64(0); i < n; i += SectorSize {
			c.Encrypt(buf[i:i+SectorSize], zero, uint64((start+done+i)/SectorSize))
		}
		if _, err := w.WriteAt(buf[:n], start+done); err != nil {
			return err
		}
		done += n
		if progress != nil {
			progress(done, size)
		}
	}
	return nil
}

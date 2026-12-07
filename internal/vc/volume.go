// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package vc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/go-encryptions/xts"
)

// PasswordFunc returns the VeraCrypt password for a header with the given salt.
// ykvera uses the salt as the YubiKey challenge, so the password depends on it.
type PasswordFunc func(salt []byte) ([]byte, error)

// Volume is an unlocked volume. ReadAt/WriteAt address the decrypted data area
// (offset 0 = first byte of the filesystem); any alignment is accepted.
type Volume struct {
	f         *os.File
	c         *xts.Cipher
	cipher    Cipher
	start     int64 // byte offset of the data area in the file
	size      int64 // size of the data area
	readOnly  bool
	trueCrypt bool
	mu        sync.RWMutex // serialises read-modify-write of partial sectors
	// UsedBackup reports that the primary header failed and the backup header was used.
	UsedBackup bool
}

// Open unlocks the volume at path. It tries the primary header first, then the
// backup header at the end of the file. pass is called once per distinct salt.
func Open(path string, pim int, readOnly bool, pass PasswordFunc) (*Volume, error) {
	flag := os.O_RDWR
	if readOnly {
		flag = os.O_RDONLY
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if fi.Size() < 2*HeaderGroupSize+SectorSize {
		f.Close()
		return nil, errors.New("vc: file too small to be a VeraCrypt volume")
	}

	offsets := []int64{0, fi.Size() - HeaderGroupSize}
	tried := map[string]error{}
	var lastErr error = ErrBadHeader
	for i, off := range offsets {
		raw := make([]byte, HeaderSize)
		if _, err := f.ReadAt(raw, off); err != nil {
			lastErr = err
			continue
		}
		salt := Salt(raw)
		if err, seen := tried[string(salt)]; seen {
			lastErr = err
			continue // same salt and same password would give the same result
		}
		pw, err := pass(salt)
		if err != nil {
			f.Close()
			return nil, err
		}
		h, err := UnlockHeader(raw, pw, pim)
		clear(pw)
		tried[string(salt)] = err
		if err != nil {
			lastErr = err
			continue
		}
		v, err := newVolume(f, h, fi.Size(), readOnly)
		clear(h.MasterKey[:])
		if err != nil {
			f.Close()
			return nil, err
		}
		v.UsedBackup = i == 1
		return v, nil
	}
	f.Close()
	return nil, lastErr
}

func newVolume(f *os.File, h *Header, fileSize int64, readOnly bool) (*Volume, error) {
	start, size := int64(h.EncAreaStart), int64(h.EncAreaSize)
	if start < HeaderGroupSize || start+size > fileSize {
		return nil, fmt.Errorf("vc: encrypted area [%d,+%d) outside file of %d bytes", start, size, fileSize)
	}
	c, err := h.Cipher.xts(h.MasterKey[:])
	if err != nil {
		return nil, err
	}
	return &Volume{f: f, c: c, cipher: h.Cipher, start: start, size: size, readOnly: readOnly, trueCrypt: h.TrueCrypt}, nil
}

// Size is the size of the decrypted data area in bytes.
func (v *Volume) Size() int64 { return v.size }

// Cipher is the cipher the volume is encrypted with.
func (v *Volume) Cipher() Cipher { return v.cipher }

// TrueCrypt reports that the volume has TrueCrypt headers. Its data can be
// read and written as usual; Rekey converts the headers to VeraCrypt.
func (v *Volume) TrueCrypt() bool { return v.trueCrypt }

// ReadOnly reports whether the volume was opened read-only.
func (v *Volume) ReadOnly() bool { return v.readOnly }

// unit returns the XTS data unit number of a sector-aligned data-area offset.
// VeraCrypt numbers data units from the start of the file, not of the data area.
func (v *Volume) unit(off int64) uint64 { return uint64((v.start + off) / SectorSize) }

// readSectors reads and decrypts whole sectors at an aligned data-area offset.
func (v *Volume) readSectors(buf []byte, off int64) error {
	if _, err := v.f.ReadAt(buf, v.start+off); err != nil {
		return err
	}
	for i := 0; i < len(buf); i += SectorSize {
		s := buf[i : i+SectorSize]
		v.c.Decrypt(s, s, v.unit(off+int64(i)))
	}
	return nil
}

// writeSectors encrypts (in place; buf is clobbered) and writes whole sectors.
func (v *Volume) writeSectors(buf []byte, off int64) error {
	for i := 0; i < len(buf); i += SectorSize {
		s := buf[i : i+SectorSize]
		v.c.Encrypt(s, s, v.unit(off+int64(i)))
	}
	_, err := v.f.WriteAt(buf, v.start+off)
	return err
}

func (v *Volume) clamp(n int, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("vc: negative offset")
	}
	if off >= v.size {
		return 0, io.EOF
	}
	if rem := v.size - off; int64(n) > rem {
		return int(rem), nil
	}
	return n, nil
}

// span returns the sector-aligned range covering [off, off+n).
func span(off int64, n int) (int64, int64) {
	a := off &^ (SectorSize - 1)
	b := (off + int64(n) + SectorSize - 1) &^ (SectorSize - 1)
	return a, b
}

// ReadAt implements io.ReaderAt over the decrypted data area.
func (v *Volume) ReadAt(p []byte, off int64) (int, error) {
	n, err := v.clamp(len(p), off)
	if n == 0 {
		return 0, err
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	a, b := span(off, n)
	if a == off && b == off+int64(n) {
		if err := v.readSectors(p[:n], off); err != nil {
			return 0, err
		}
	} else {
		buf := make([]byte, b-a)
		if err := v.readSectors(buf, a); err != nil {
			return 0, err
		}
		copy(p, buf[off-a:off-a+int64(n)])
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// WriteAt implements io.WriterAt over the decrypted data area.
func (v *Volume) WriteAt(p []byte, off int64) (int, error) {
	if v.readOnly {
		return 0, errors.New("vc: volume is read-only")
	}
	n, err := v.clamp(len(p), off)
	if n == 0 {
		if err == io.EOF {
			err = errors.New("vc: write beyond end of volume")
		}
		return 0, err
	}
	a, b := span(off, n)
	buf := make([]byte, b-a)
	if a == off && b == off+int64(n) {
		v.mu.RLock() // aligned writes never touch bytes outside p
		defer v.mu.RUnlock()
	} else {
		v.mu.Lock()
		defer v.mu.Unlock()
		// Read-modify-write the partial first/last sectors.
		if err := v.readSectors(buf[:SectorSize], a); err != nil {
			return 0, err
		}
		if b-a > SectorSize {
			last := len(buf) - SectorSize
			if err := v.readSectors(buf[last:], b-SectorSize); err != nil {
				return 0, err
			}
		}
	}
	copy(buf[off-a:], p[:n])
	if err := v.writeSectors(buf, a); err != nil {
		return 0, err
	}
	if n < len(p) {
		return n, errors.New("vc: write truncated at end of volume")
	}
	return n, nil
}

// Sync flushes the backing file.
func (v *Volume) Sync() error { return v.f.Sync() }

// Close syncs and closes the backing file. The cipher keys are dropped with v.
func (v *Volume) Close() error {
	var err error
	if !v.readOnly {
		err = v.f.Sync()
	}
	if cerr := v.f.Close(); err == nil {
		err = cerr
	}
	v.c = nil
	return err
}

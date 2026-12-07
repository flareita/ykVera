// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Package vc implements the subset of the VeraCrypt volume format that ykvera
// supports: normal (non-hidden, non-system) file-hosted volumes encrypted with
// AES-256, Serpent-256 or Twofish-256 in XTS mode, header key derived with
// PBKDF2-HMAC-SHA512.
//
// The resulting volumes are standard VeraCrypt volumes and can be opened by
// stock VeraCrypt (or `cryptsetup --type tcrypt --veracrypt`) with the same
// password.
//
// TrueCrypt 6.x/7.x volumes with the same ciphers and a RIPEMD-160 or SHA-512
// header key can be opened too. Rewriting their headers (Rekey) converts them
// to the VeraCrypt format; the data area is the same in both formats.
package vc

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"hash"
	"hash/crc32"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/ripemd160" //nolint:staticcheck // legacy hash, kept for TrueCrypt compatibility
)

const (
	SectorSize = 512 // VeraCrypt data unit size; also the only sector size supported here

	HeaderSize      = 512    // one volume header
	SaltSize        = 64     // plaintext salt at the start of every header
	HeaderGroupSize = 131072 // header area at the start and backup area at the end (normal + hidden slot)
	DataOffset      = HeaderGroupSize

	// MasterKeyAreaSize is the key area in the header. A single cipher in XTS
	// mode uses the first 64 bytes: 32 for the data key, 32 for the tweak key.
	MasterKeyAreaSize = 256

	headerVersion     = 5
	minProgramVersion = 0x010b

	// minTrueCryptVersion is the first TrueCrypt header version (TrueCrypt
	// 6.0) with the header layout and the backup header used here. Before
	// version 5 the sector size field is zero and means 512.
	minTrueCryptVersion = 4

	// Offsets into the 512-byte header (the encrypted part starts at SaltSize).
	offMagic      = 64
	offVersion    = 68
	offMinProgVer = 70
	offKeyCRC     = 72
	offVolCreated = 76
	offHdrCreated = 84
	offHiddenSize = 92
	offVolumeSize = 100
	offEncStart   = 108
	offEncSize    = 116
	offFlags      = 124
	offSectorSize = 128
	offHeaderCRC  = 252
	offMasterKey  = 256
)

var (
	veraMagic = []byte("VERA")
	trueMagic = []byte("TRUE")
)

// ErrBadHeader means the header did not decrypt to a valid VeraCrypt header with this
// password/PIM. That covers both a wrong password and a volume using a cipher or KDF
// this tool does not implement.
var ErrBadHeader = errors.New("vc: header did not decrypt (wrong YubiKey/passphrase/PIM, or volume is not AES/Serpent/Twofish + SHA-512, or TrueCrypt RIPEMD-160/SHA-512)")

// Iterations returns the PBKDF2-SHA512 iteration count VeraCrypt uses for a
// non-system volume with the given PIM (0 = default).
func Iterations(pim int) int {
	if pim <= 0 {
		return 500000
	}
	return 15000 + pim*1000
}

// HeaderKey derives the 64-byte XTS header key from the password and salt.
func HeaderKey(password, salt []byte, pim int) []byte {
	return pbkdf2.Key(password, salt, Iterations(pim), xtsKeySize, sha512.New)
}

// trueCryptKDFs are the TrueCrypt header key derivations ykvera accepts, in
// the order they are tried. TrueCrypt has no PIM: the iteration counts are fixed.
var trueCryptKDFs = []struct {
	hash  func() hash.Hash
	iters int
}{
	{ripemd160.New, 2000}, // TrueCrypt's default
	{sha512.New, 1000},
}

// UnlockHeader derives the header key from password and decrypts raw. It
// tries the VeraCrypt format first; with PIM 0 it then tries the TrueCrypt
// formats, which have no PIM.
func UnlockHeader(raw, password []byte, pim int) (*Header, error) {
	if len(raw) < HeaderSize {
		return nil, errors.New("vc: short header")
	}
	k := newHeaderKeys(password, Salt(raw), pim)
	defer k.clear()
	return k.unlock(raw)
}

// headerKeys derives the header keys of one salt and password lazily and
// keeps them, so headers sharing a salt cost one key derivation per format.
type headerKeys struct {
	password, salt []byte
	pim            int
	keys           map[int][]byte // 0 = VeraCrypt, i = trueCryptKDFs[i-1]
}

func newHeaderKeys(password, salt []byte, pim int) *headerKeys {
	return &headerKeys{
		password: append([]byte(nil), password...),
		salt:     append([]byte(nil), salt...),
		pim:      pim,
		keys:     map[int][]byte{},
	}
}

func (k *headerKeys) key(i int) []byte {
	if key, ok := k.keys[i]; ok {
		return key
	}
	var key []byte
	if i == 0 {
		key = HeaderKey(k.password, k.salt, k.pim)
	} else {
		t := trueCryptKDFs[i-1]
		key = pbkdf2.Key(k.password, k.salt, t.iters, xtsKeySize, t.hash)
	}
	k.keys[i] = key
	return key
}

func (k *headerKeys) unlock(raw []byte) (*Header, error) {
	h, err := decryptWithMagic(raw, k.key(0), veraMagic)
	if err != ErrBadHeader || k.pim != 0 {
		return h, err
	}
	for i := range trueCryptKDFs {
		h, err = decryptWithMagic(raw, k.key(i+1), trueMagic)
		if err != ErrBadHeader {
			return h, err
		}
	}
	return nil, ErrBadHeader
}

func (k *headerKeys) clear() {
	clear(k.password)
	for _, key := range k.keys {
		clear(key)
	}
}

// Header is the decrypted content of a volume header.
type Header struct {
	Salt             [SaltSize]byte
	Version          uint16
	MinProgVer       uint16
	VolumeSize       uint64
	EncAreaStart     uint64
	EncAreaSize      uint64
	HiddenVolumeSize uint64
	Flags            uint32
	SectorSize       uint32
	MasterKey        [MasterKeyAreaSize]byte
	// Cipher is not stored in the header: it is whichever cipher decrypts it.
	Cipher Cipher
	// TrueCrypt reports a TrueCrypt header ("TRUE" magic). EncryptHeader
	// always writes a VeraCrypt header.
	TrueCrypt bool
}

// Salt returns the plaintext salt of a raw (encrypted) header.
func Salt(raw []byte) []byte {
	s := make([]byte, SaltSize)
	copy(s, raw[:SaltSize])
	return s
}

// DecryptHeader decrypts and validates a raw 512-byte header using an already
// derived header key. Like VeraCrypt, it finds the cipher by trial: the header
// does not say which one was used.
func DecryptHeader(raw, headerKey []byte) (*Header, error) {
	return decryptWithMagic(raw, headerKey, veraMagic)
}

func decryptWithMagic(raw, headerKey, magic []byte) (*Header, error) {
	if len(raw) < HeaderSize {
		return nil, errors.New("vc: short header")
	}
	for _, c := range Ciphers {
		h, err := decryptHeader(raw, headerKey, c, magic)
		if err != ErrBadHeader {
			return h, err
		}
	}
	return nil, ErrBadHeader
}

func decryptHeader(raw, headerKey []byte, ciph Cipher, magic []byte) (*Header, error) {
	c, err := ciph.xts(headerKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, HeaderSize)
	copy(plain, raw[:SaltSize])
	// The encrypted area (448 bytes) is the first 28 blocks of XTS data unit 0.
	c.Decrypt(plain[SaltSize:], raw[SaltSize:HeaderSize], 0)
	defer clear(plain)

	if !bytes.Equal(plain[offMagic:offMagic+4], magic) {
		return nil, ErrBadHeader
	}
	be := binary.BigEndian
	if crc32.ChecksumIEEE(plain[offMasterKey:HeaderSize]) != be.Uint32(plain[offKeyCRC:]) {
		return nil, ErrBadHeader
	}
	if crc32.ChecksumIEEE(plain[offMagic:offHeaderCRC]) != be.Uint32(plain[offHeaderCRC:]) {
		return nil, ErrBadHeader
	}

	h := &Header{
		Version:          be.Uint16(plain[offVersion:]),
		MinProgVer:       be.Uint16(plain[offMinProgVer:]),
		HiddenVolumeSize: be.Uint64(plain[offHiddenSize:]),
		VolumeSize:       be.Uint64(plain[offVolumeSize:]),
		EncAreaStart:     be.Uint64(plain[offEncStart:]),
		EncAreaSize:      be.Uint64(plain[offEncSize:]),
		Flags:            be.Uint32(plain[offFlags:]),
		SectorSize:       be.Uint32(plain[offSectorSize:]),
		Cipher:           ciph,
		TrueCrypt:        bytes.Equal(magic, trueMagic),
	}
	copy(h.Salt[:], plain[:SaltSize])
	copy(h.MasterKey[:], plain[offMasterKey:])

	if h.TrueCrypt {
		if h.Version < minTrueCryptVersion {
			return nil, errors.New("vc: TrueCrypt volume older than TrueCrypt 6.0 is not supported")
		}
		if h.Version < headerVersion && h.SectorSize == 0 {
			h.SectorSize = SectorSize
		}
	} else if h.Version < headerVersion {
		return nil, errors.New("vc: header version too old")
	}
	if h.SectorSize != SectorSize {
		return nil, errors.New("vc: only 512-byte sector volumes are supported")
	}
	if h.HiddenVolumeSize != 0 {
		return nil, errors.New("vc: hidden volumes are not supported")
	}
	if h.EncAreaStart%SectorSize != 0 || h.EncAreaSize%SectorSize != 0 || h.EncAreaSize == 0 {
		return nil, errors.New("vc: malformed encrypted area")
	}
	return h, nil
}

// ToVeraCrypt turns a TrueCrypt header into the equivalent VeraCrypt header:
// same master key, cipher and areas, current header version. The caller then
// encrypts it with EncryptHeader and a VeraCrypt header key.
func (h *Header) ToVeraCrypt() {
	if !h.TrueCrypt {
		return
	}
	h.TrueCrypt = false
	h.Version = headerVersion
	h.MinProgVer = minProgramVersion
	h.SectorSize = SectorSize
}

// EncryptHeader serialises and encrypts h with an already derived header key.
func EncryptHeader(h *Header, headerKey []byte) ([]byte, error) {
	if h.TrueCrypt {
		return nil, errors.New("vc: convert the TrueCrypt header with ToVeraCrypt before encrypting it")
	}
	c, err := h.Cipher.xts(headerKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, HeaderSize)
	defer clear(plain)
	be := binary.BigEndian
	copy(plain[:SaltSize], h.Salt[:])
	copy(plain[offMagic:], veraMagic)
	be.PutUint16(plain[offVersion:], h.Version)
	be.PutUint16(plain[offMinProgVer:], h.MinProgVer)
	// Creation timestamps (offVolCreated, offHdrCreated) are left zero, as current VeraCrypt does.
	be.PutUint64(plain[offHiddenSize:], h.HiddenVolumeSize)
	be.PutUint64(plain[offVolumeSize:], h.VolumeSize)
	be.PutUint64(plain[offEncStart:], h.EncAreaStart)
	be.PutUint64(plain[offEncSize:], h.EncAreaSize)
	be.PutUint32(plain[offFlags:], h.Flags)
	be.PutUint32(plain[offSectorSize:], h.SectorSize)
	copy(plain[offMasterKey:], h.MasterKey[:])
	be.PutUint32(plain[offKeyCRC:], crc32.ChecksumIEEE(plain[offMasterKey:HeaderSize]))
	be.PutUint32(plain[offHeaderCRC:], crc32.ChecksumIEEE(plain[offMagic:offHeaderCRC]))

	out := make([]byte, HeaderSize)
	copy(out[:SaltSize], h.Salt[:])
	c.Encrypt(out[SaltSize:], plain[SaltSize:], 0)
	return out, nil
}

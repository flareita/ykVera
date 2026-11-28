// Package vc implements the subset of the VeraCrypt volume format that ykvera
// supports: normal (non-hidden, non-system) file-hosted volumes encrypted with
// AES-256 or Twofish-256 in XTS mode, header key derived with PBKDF2-HMAC-SHA512.
//
// The resulting volumes are standard VeraCrypt volumes and can be opened by
// stock VeraCrypt (or `cryptsetup --type tcrypt --veracrypt`) with the same
// password.
package vc

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"hash/crc32"

	"golang.org/x/crypto/pbkdf2"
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

var veraMagic = []byte("VERA")

// ErrBadHeader means the header did not decrypt to a valid VeraCrypt header with this
// password/PIM. That covers both a wrong password and a volume using a cipher or KDF
// this tool does not implement.
var ErrBadHeader = errors.New("vc: header did not decrypt (wrong YubiKey/passphrase/PIM, or volume is not AES/Twofish + SHA-512)")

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
	if len(raw) < HeaderSize {
		return nil, errors.New("vc: short header")
	}
	for _, c := range Ciphers {
		h, err := decryptHeader(raw, headerKey, c, veraMagic)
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
	}
	copy(h.Salt[:], plain[:SaltSize])
	copy(h.MasterKey[:], plain[offMasterKey:])

	if h.Version < headerVersion {
		return nil, errors.New("vc: header version too old (TrueCrypt-era volume)")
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

// EncryptHeader serialises and encrypts h with an already derived header key.
func EncryptHeader(h *Header, headerKey []byte) ([]byte, error) {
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

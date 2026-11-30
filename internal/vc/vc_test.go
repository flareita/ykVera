package vc

import (
	"bytes"
	"crypto/rand"
	"crypto/sha512"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
	oldxts "golang.org/x/crypto/xts"
)

func fixed(pw string) PasswordFunc {
	return func([]byte) ([]byte, error) { return []byte(pw), nil }
}

// testdata/vc_1-sha512-xts-aes comes from the cryptsetup test suite
// (tests/tcrypt-images.tar.xz): a volume created by VeraCrypt with password
// "aaaaaaaaaaaa", SHA-512 + AES, holding a FAT filesystem with serial DEAD-BABE.
func TestOpenStockVeraCryptVolume(t *testing.T) {
	v, err := Open("testdata/vc_1-sha512-xts-aes", 0, true, fixed("aaaaaaaaaaaa"))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if want := int64(299008 - 2*HeaderGroupSize); v.Size() != want {
		t.Fatalf("size %d, want %d", v.Size(), want)
	}
	boot := make([]byte, SectorSize)
	if _, err := v.ReadAt(boot, 0); err != nil {
		t.Fatal(err)
	}
	if boot[510] != 0x55 || boot[511] != 0xAA {
		t.Fatalf("no boot signature in decrypted sector 0: % x", boot[500:])
	}
	if !bytes.Contains(boot[:0x60], []byte{0xBE, 0xBA, 0xAD, 0xDE}) {
		t.Fatalf("FAT serial DEAD-BABE not found in decrypted boot sector")
	}
	// Unaligned read must agree with the aligned one.
	part := make([]byte, 100)
	if _, err := v.ReadAt(part, 450); err != nil {
		t.Fatal(err)
	}
	full := make([]byte, 2*SectorSize)
	v.ReadAt(full, 0)
	if !bytes.Equal(part, full[450:550]) {
		t.Fatal("unaligned read mismatch")
	}
}

func TestWrongPassword(t *testing.T) {
	_, err := Open("testdata/vc_1-sha512-xts-aes", 0, true, fixed("bbbbbbbbbbbb"))
	if !errors.Is(err, ErrBadHeader) {
		t.Fatalf("got %v, want ErrBadHeader", err)
	}
}

func TestCreateWriteReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	pass := func(salt []byte) ([]byte, error) {
		return append([]byte("salt-dependent-"), salt[:8]...), nil
	}
	const size = 2*HeaderGroupSize + 2<<20
	if err := Create(path, CreateOptions{Size: size, PIM: 1}, pass); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw[:SaltSize], raw[size-HeaderGroupSize:size-HeaderGroupSize+SaltSize]) {
		t.Fatal("primary and backup headers must share the salt (= YubiKey challenge)")
	}

	v, err := Open(path, 1, false, pass)
	if err != nil {
		t.Fatal(err)
	}
	if v.Size() != 2<<20 {
		t.Fatalf("size %d", v.Size())
	}
	// A full (non-quick) format decrypts to zeros.
	z := make([]byte, 8192)
	v.ReadAt(z, v.Size()-8192)
	if !bytes.Equal(z, make([]byte, 8192)) {
		t.Fatal("data area does not decrypt to zeros after full format")
	}
	data := make([]byte, 3000)
	rand.Read(data)
	if _, err := v.WriteAt(data, 777); err != nil { // spans 7 sectors, both ends partial
		t.Fatal(err)
	}
	if _, err := v.WriteAt(make([]byte, 1), v.Size()); err == nil {
		t.Fatal("write past end succeeded")
	}
	v.Close()

	// The backup header must work on its own: wipe the primary.
	f, _ := os.OpenFile(path, os.O_RDWR, 0)
	f.WriteAt(make([]byte, HeaderSize), 0)
	f.Close()

	v, err = Open(path, 1, true, pass)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if !v.UsedBackup {
		t.Fatal("expected backup header to be used")
	}
	got := make([]byte, 3000+2)
	v.ReadAt(got, 776)
	if got[0] != 0 || got[len(got)-1] != 0 || !bytes.Equal(got[1:3001], data) {
		t.Fatal("read back mismatch or neighbouring bytes clobbered")
	}
	if _, err := v.WriteAt([]byte{1}, 0); err == nil {
		t.Fatal("write to read-only volume succeeded")
	}
}

func TestWrongPIM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	if err := Create(path, CreateOptions{Size: 2*HeaderGroupSize + MinDataSize, PIM: 2, Quick: true}, fixed("pw")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, 3, true, fixed("pw")); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("got %v", err)
	}
}

// testdata/tc_5-sha512-xts-twofish (cryptsetup test suite) was made by
// TrueCrypt: same sector encryption, key layout and header layout as VeraCrypt,
// only the magic ("TRUE") and PBKDF2 iteration count (1000) differ. It checks
// Twofish-XTS against real-world output.
func TestOpenStockTwofishVolume(t *testing.T) {
	const path = "testdata/tc_5-sha512-xts-twofish"
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, _ := f.Stat()
	raw := make([]byte, HeaderSize)
	f.ReadAt(raw, 0)
	key := pbkdf2.Key([]byte("aaaaaaaaaaaa"), Salt(raw), 1000, xtsKeySize, sha512.New)

	if _, err := decryptHeader(raw, key, AES, []byte("TRUE")); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("AES must not decrypt a Twofish header, got %v", err)
	}
	h, err := decryptHeader(raw, key, Twofish, []byte("TRUE"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := newVolume(f, h, fi.Size(), true)
	if err != nil {
		t.Fatal(err)
	}
	boot := make([]byte, SectorSize)
	if _, err := v.ReadAt(boot, 0); err != nil {
		t.Fatal(err)
	}
	if boot[510] != 0x55 || boot[511] != 0xAA || !bytes.Contains(boot[:0x60], []byte{0xBE, 0xBA, 0xAD, 0xDE}) {
		t.Fatalf("Twofish-XTS decryption of sector 0 is wrong: % x", boot[:64])
	}
}

func TestCreateDoesNotOverwriteExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.hc")
	original := []byte("existing volume bytes, must not be touched")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	err := Create(path, CreateOptions{
		Size:  2*HeaderGroupSize + MinDataSize,
		Quick: true,
	}, fixed("pw"))
	if err == nil {
		t.Fatal("Create succeeded on an existing file")
	}
	if !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("error = %v, want a refusal to overwrite", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("Create modified an existing file")
	}
}

func TestCreateTwofish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tf.hc")
	opt := CreateOptions{Size: 2*HeaderGroupSize + MinDataSize, PIM: 1, Cipher: Twofish}
	if err := Create(path, opt, fixed("pw")); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, 1, false, fixed("pw"))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.Cipher() != Twofish {
		t.Fatalf("cipher %v, want twofish", v.Cipher())
	}
	z := make([]byte, 4096)
	v.ReadAt(z, 12345)
	if !bytes.Equal(z, make([]byte, 4096)) {
		t.Fatal("full format does not decrypt to zeros")
	}
	msg := []byte("twofish round trip")
	v.WriteAt(msg, 1000)
	got := make([]byte, len(msg))
	v.ReadAt(got, 1000)
	if !bytes.Equal(got, msg) {
		t.Fatal("read back mismatch")
	}
}

func TestCreateSerpent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serpent.hc")
	opt := CreateOptions{Size: 2*HeaderGroupSize + MinDataSize, PIM: 1, Cipher: Serpent}
	if err := Create(path, opt, fixed("pw")); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, 1, false, fixed("pw"))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.Cipher() != Serpent {
		t.Fatalf("cipher %v, want serpent", v.Cipher())
	}
	z := make([]byte, 4096)
	v.ReadAt(z, 12345)
	if !bytes.Equal(z, make([]byte, 4096)) {
		t.Fatal("full format does not decrypt to zeros")
	}
	msg := []byte("serpent round trip")
	v.WriteAt(msg, 1000)
	got := make([]byte, len(msg))
	v.ReadAt(got, 1000)
	if !bytes.Equal(got, msg) {
		t.Fatal("read back mismatch")
	}
}

func TestParseCipher(t *testing.T) {
	for _, s := range []string{"aes", "AES", "serpent", "Serpent", "twofish", "Twofish"} {
		if _, err := ParseCipher(s); err != nil {
			t.Fatal(s, err)
		}
	}
	if _, err := ParseCipher("camellia"); err == nil {
		t.Fatal("camellia accepted")
	}
}

// TestXTSMatchesXCrypto locks the fused go-encryptions/xts output to the
// portable x/crypto implementation, for every cipher and data unit size, so an
// upgrade cannot silently change the on-disk format.
func TestXTSMatchesXCrypto(t *testing.T) {
	for _, ciph := range Ciphers {
		block, err := ciph.block()
		if err != nil {
			t.Fatal(err)
		}
		for round := 0; round < 4; round++ {
			key := make([]byte, xtsKeySize)
			if _, err := rand.Read(key); err != nil {
				t.Fatal(err)
			}
			fused, err := ciph.xts(key)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := oldxts.NewCipher(block, key)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range []int{SectorSize, 4096} {
				plain := make([]byte, n)
				if _, err := rand.Read(plain); err != nil {
					t.Fatal(err)
				}
				unit := uint64(round*10000 + n)
				want := make([]byte, n)
				ref.Encrypt(want, plain, unit)
				got := make([]byte, n)
				fused.Encrypt(got, plain, unit)
				if !bytes.Equal(got, want) {
					t.Fatalf("%v: XTS output differs from x/crypto (n=%d)", ciph, n)
				}
				back := make([]byte, n)
				fused.Decrypt(back, got, unit)
				if !bytes.Equal(back, plain) {
					t.Fatalf("%v: XTS decrypt round trip failed (n=%d)", ciph, n)
				}
			}
		}
	}
}

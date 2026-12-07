// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package vc

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func readSalt(t *testing.T, path string, off int64) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw := make([]byte, HeaderSize)
	if _, err := f.ReadAt(raw, off); err != nil {
		t.Fatal(err)
	}
	return Salt(raw)
}

func TestRekeyChangesPasswordAndPIM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	oldPass := func(salt []byte) ([]byte, error) { return append([]byte("old-"), salt[:8]...), nil }
	newPass := func(salt []byte) ([]byte, error) { return append([]byte("new-"), salt[:8]...), nil }

	const size = 2*HeaderGroupSize + 2<<20
	if err := Create(path, CreateOptions{Size: size, PIM: 1}, oldPass); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, 1, false, oldPass)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("survives a rekey")
	if _, err := v.WriteAt(msg, 777); err != nil {
		t.Fatal(err)
	}
	v.Close()

	oldPrimary := readSalt(t, path, 0)
	oldBackup := readSalt(t, path, size-HeaderGroupSize)

	if err := Rekey(path, 1, oldPass, 2, newPass); err != nil {
		t.Fatal(err)
	}

	if _, err := Open(path, 1, true, oldPass); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("old password after rekey: got %v, want ErrBadHeader", err)
	}

	v, err = Open(path, 2, false, newPass)
	if err != nil {
		t.Fatal(err)
	}
	if v.UsedBackup {
		t.Fatal("primary header should be valid after rekey")
	}
	got := make([]byte, len(msg))
	if _, err := v.ReadAt(got, 777); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatalf("data changed by rekey: %q", got)
	}
	v.Close()

	newPrimary := readSalt(t, path, 0)
	newBackup := readSalt(t, path, size-HeaderGroupSize)
	if !bytes.Equal(newPrimary, newBackup) {
		t.Fatal("primary and backup salts differ after rekey")
	}
	if bytes.Equal(newPrimary, oldPrimary) || bytes.Equal(newPrimary, oldBackup) {
		t.Fatal("rekey did not generate a fresh salt")
	}

	// The backup header must also open with the new password on its own.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, HeaderSize), 0); err != nil {
		t.Fatal(err)
	}
	f.Close()

	v, err = Open(path, 2, true, newPass)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if !v.UsedBackup {
		t.Fatal("expected backup header to be used")
	}
	if _, err := v.ReadAt(got, 777); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatalf("backup header data mismatch: %q", got)
	}
}

// Rekey must be able to adopt a volume that still uses a typed password and
// turn it into a salt/YubiKey-derived one without touching the data.
func TestRekeyFromTypedPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	typed := fixed("correct horse battery staple")
	derived := func(salt []byte) ([]byte, error) { return append([]byte("key-"), salt[:8]...), nil }

	if err := Create(path, CreateOptions{Size: 2*HeaderGroupSize + MinDataSize}, typed); err != nil {
		t.Fatal(err)
	}
	if err := Rekey(path, 0, typed, 0, derived); err != nil {
		t.Fatal(err)
	}

	if _, err := Open(path, 0, true, fixed("correct horse battery staple")); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("typed password after adoption: got %v, want ErrBadHeader", err)
	}
	v, err := Open(path, 0, true, derived)
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
}

func TestRekeyWrongOldPasswordLeavesVolumeAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	pass := fixed("right")
	if err := Create(path, CreateOptions{Size: 2*HeaderGroupSize + MinDataSize, Quick: true}, pass); err != nil {
		t.Fatal(err)
	}
	before := readSalt(t, path, 0)

	err := Rekey(path, 0, fixed("wrong"), 0, fixed("new"))
	if !errors.Is(err, ErrBadHeader) {
		t.Fatalf("got %v, want ErrBadHeader", err)
	}
	if after := readSalt(t, path, 0); !bytes.Equal(before, after) {
		t.Fatal("failed rekey modified the header")
	}
	v, err := Open(path, 0, true, pass)
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
}

// A damaged primary header must not prevent a rekey: the backup is enough,
// and both headers are rewritten afterwards.
func TestRekeyRepairsDamagedPrimary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	oldPass := fixed("old")
	newPass := fixed("new")
	const size = 2*HeaderGroupSize + MinDataSize
	if err := Create(path, CreateOptions{Size: size, Quick: true}, oldPass); err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, HeaderSize), 0); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if err := Rekey(path, 0, oldPass, 0, newPass); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, 0, true, newPass)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.UsedBackup {
		t.Fatal("rekey should have repaired the primary header")
	}
}

func TestReencryptHeadersKeepsSaltAndData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	oldPass := func(salt []byte) ([]byte, error) { return append([]byte("old-"), salt[:8]...), nil }
	newPass := func(salt []byte) ([]byte, error) { return append([]byte("new-"), salt[:8]...), nil }
	const size = 2*HeaderGroupSize + MinDataSize
	if err := Create(path, CreateOptions{Size: size, PIM: 1, Quick: true}, oldPass); err != nil {
		t.Fatal(err)
	}
	v, err := Open(path, 1, false, oldPass)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("survives a header rewrite")
	if _, err := v.WriteAt(msg, 4242); err != nil {
		t.Fatal(err)
	}
	v.Close()
	salt := readSalt(t, path, 0)

	if err := ReencryptHeaders(path, 1, oldPass, newPass); err != nil {
		t.Fatal(err)
	}

	if got := readSalt(t, path, 0); !bytes.Equal(got, salt) {
		t.Fatal("the primary salt changed")
	}
	if got := readSalt(t, path, size-HeaderGroupSize); !bytes.Equal(got, salt) {
		t.Fatal("the backup salt changed")
	}
	if _, err := Open(path, 1, true, oldPass); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("old password after the rewrite: got %v, want ErrBadHeader", err)
	}
	v, err = Open(path, 1, true, newPass)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.UsedBackup {
		t.Fatal("the primary header should open with the new password")
	}
	got := make([]byte, len(msg))
	if _, err := v.ReadAt(got, 4242); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatalf("data changed by the header rewrite: %q", got)
	}
}

func TestRekeyRejectsLongPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	if err := Create(path, CreateOptions{Size: 2*HeaderGroupSize + MinDataSize, Quick: true}, fixed("old")); err != nil {
		t.Fatal(err)
	}
	err := Rekey(path, 0, fixed("old"), 0, fixed(string(make([]byte, MaxPasswordSize+1))))
	if err == nil {
		t.Fatal("expected an error for a password longer than 128 bytes")
	}
}

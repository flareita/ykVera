// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package windriver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedSHA256ForArch(t *testing.T) {
	x64, err := ExpectedSHA256ForArch("amd64")
	if err != nil {
		t.Fatal(err)
	}
	if x64 != x64SHA256 {
		t.Fatalf("amd64 hash = %s", x64)
	}

	arm64, err := ExpectedSHA256ForArch("arm64")
	if err != nil {
		t.Fatal(err)
	}
	if arm64 != arm64SHA256 {
		t.Fatalf("arm64 hash = %s", arm64)
	}

	if _, err := ExpectedSHA256ForArch("386"); err == nil {
		t.Fatal("386 should be unsupported")
	}
}

func TestArchDirFor(t *testing.T) {
	cases := map[string]string{
		"amd64": "x64",
		"arm64": "arm64",
	}
	for goarch, want := range cases {
		got, err := archDirFor(goarch)
		if err != nil {
			t.Fatalf("%s: %v", goarch, err)
		}
		if got != want {
			t.Errorf("%s: %s, want %s", goarch, got, want)
		}
	}
	if _, err := archDirFor("386"); err == nil {
		t.Fatal("386 should be unsupported")
	}
}

func TestHashAndVerifyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "driver.sys")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}

	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	got, err := HashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
	if err := VerifyFile(path, strings.ToUpper(want)); err != nil {
		t.Fatalf("verify uppercase hash: %v", err)
	}
	if err := VerifyFile(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong hash should fail")
	}
}

func TestNormalizedDefaults(t *testing.T) {
	root := t.TempDir()
	t.Setenv("SystemRoot", root)
	source := filepath.Join(root, "veracrypt.sys")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts, err := (Options{SourcePath: source, ExpectedSHA256: strings.Repeat("a", 64)}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	if opts.ServiceName != ServiceName {
		t.Errorf("service name = %s", opts.ServiceName)
	}
	wantPath := filepath.Join(root, "System32", "drivers", DriverFileName)
	if opts.DriverPath != wantPath {
		t.Errorf("driver path = %s, want %s", opts.DriverPath, wantPath)
	}
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

package mount

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallNFSServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dst := filepath.Join(home, ".fuse-t", "usr", "local", "bin", "go-nfsv4")

	for i := 0; i < 2; i++ {
		if err := installNFSServer(); err != nil {
			t.Fatalf("install #%d: %v", i+1, err)
		}
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, nfsServer) {
		t.Fatal("installed NFS server differs from the embedded one")
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, want 0755", info.Mode().Perm())
	}
}

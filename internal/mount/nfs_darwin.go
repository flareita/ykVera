// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

//go:generate python3 ../../scripts/fuset.py

package mount

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
)

// nfsServer is FUSE-T's NFS server, which is the mount program of its library.
// The statically linked library looks for it at $HOME/.fuse-t/usr/local/bin/go-nfsv4,
// so ykvera installs its own copy there and needs no system-wide FUSE-T.
//
//go:embed bin/go-nfsv4
var nfsServer []byte

// installNFSServer writes the embedded NFS server to the place the FUSE-T
// library expects it, unless an identical copy is already there.
func installNFSServer() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".fuse-t", "usr", "local", "bin")
	dst := filepath.Join(dir, "go-nfsv4")
	if current, err := os.ReadFile(dst); err == nil && bytes.Equal(current, nfsServer) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".go-nfsv4-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(nfsServer); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

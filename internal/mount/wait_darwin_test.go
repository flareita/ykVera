// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

package mount

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWaitImageAppears(t *testing.T) {
	dir := t.TempDir()
	s := &Session{fuseDir: dir, mountDone: make(chan struct{})}
	go func() {
		time.Sleep(100 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(dir, imageName), []byte("image"), 0o600); err != nil {
			t.Error(err)
		}
	}()
	if err := s.waitImage(2 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestWaitImageAlreadyThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, imageName), []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{fuseDir: dir, mountDone: make(chan struct{})}
	if err := s.waitImage(time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestWaitImageReportsMountError(t *testing.T) {
	s := &Session{fuseDir: t.TempDir(), mountDone: make(chan struct{})}
	wantErr := errors.New("fuse mount failed")
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.mountErr = wantErr
		close(s.mountDone)
	}()
	err := s.waitImage(2 * time.Second)
	if !errors.Is(err, wantErr) {
		t.Fatalf("got %v, want %v", err, wantErr)
	}
}

func TestWaitImageTimeout(t *testing.T) {
	s := &Session{fuseDir: t.TempDir(), mountDone: make(chan struct{})}
	err := s.waitImage(150 * time.Millisecond)
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !strings.Contains(err.Error(), imageName) {
		t.Fatalf("error %q does not name %s", err, imageName)
	}
	if !strings.Contains(err.Error(), "Network Volumes") {
		t.Fatalf("error %q does not mention the Network Volumes permission", err)
	}
}

func TestFuseOptionsDoNotForceBackend(t *testing.T) {
	t.Setenv("YKVERA_FUSE_OPTS", "")
	for _, opt := range fuseOptions() {
		if strings.Contains(opt, "backend=") {
			t.Fatalf("fuseOptions forces %q; FUSE-T should use its default backend", opt)
		}
	}
}

func TestFuseOptionsHonorOverride(t *testing.T) {
	t.Setenv("YKVERA_FUSE_OPTS", "-o backend=smb")
	got := strings.Join(fuseOptions(), " ")
	if !strings.Contains(got, "-o backend=smb") {
		t.Fatalf("fuseOptions = %q, missing backend override", got)
	}
}

func TestHDIUtilHint(t *testing.T) {
	noFS := hdiutilHint("hdiutil: attach failed - nessun file system attivabile")
	if !strings.Contains(noFS, "exfat") {
		t.Errorf("no-filesystem hint = %q, want the exFAT advice", noFS)
	}
	if !strings.Contains(noFS, "HFS+") || !strings.Contains(noFS, "without -ro") {
		t.Errorf("no-filesystem hint = %q, want the HFS+ journal advice", noFS)
	}
	if strings.Contains(noFS, "Network Volumes") {
		t.Errorf("no-filesystem hint wrongly mentions Network Volumes: %q", noFS)
	}

	permission := hdiutilHint("hdiutil: attach failed - Operation not permitted")
	if !strings.Contains(permission, "Network Volumes") {
		t.Errorf("permission hint = %q, want Network Volumes", permission)
	}

	if got := hdiutilHint("hdiutil: attach failed - something else"); got != "" {
		t.Errorf("unexpected hint for an unrelated error: %q", got)
	}
}

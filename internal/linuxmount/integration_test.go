// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux && integration

// Integration tests against a real udisks2, loop devices and dm-crypt. They
// need root (or the active local session) and a running udisks2; the
// container in platform/linux/test provides both:
//
//	python3 platform/linux/test/run.py
//
// YKVERA_TESTDATA points at internal/vc/testdata (default: ../vc/testdata).

package linuxmount

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ykvera/internal/udisks"
	"ykvera/internal/vc"
	"ykvera/internal/yk"
)

func client(t *testing.T) *udisks.Client {
	t.Helper()
	// TestMain shortens the timeouts for the fakes; udev needs the real ones.
	probeTimeout, unmountDelay = 10*time.Second, 200*time.Millisecond
	c, err := udisks.Connect()
	if err != nil {
		t.Fatalf("udisks: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// noLeftovers fails if a loop device for path is still set up.
func noLeftovers(t *testing.T, c *udisks.Client, path string) {
	t.Helper()
	// udev events take a moment to reach udisks.
	deadline := time.Now().Add(5 * time.Second)
	for {
		vols, err := c.Volumes()
		if err != nil {
			t.Fatal(err)
		}
		left := ""
		for _, v := range vols {
			if v.BackingFile == path {
				left = v.LoopDevice
			}
		}
		if left == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still set up on %s", path, left)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func testdata(t *testing.T, name string) string {
	t.Helper()
	dir := os.Getenv("YKVERA_TESTDATA")
	if dir == "" {
		dir = "../vc/testdata"
	}
	src, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	// Work on a copy: a read-write mount would change the file.
	dst := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(dst, src, 0o600); err != nil {
		t.Fatal(err)
	}
	return dst
}

func kernelHas(fs string) bool {
	b, err := os.ReadFile("/proc/filesystems")
	return err == nil && bytes.Contains(b, []byte("\t"+fs+"\n"))
}

// createFormatted creates a volume the way ykvera-linux create does: the
// container in Go, the filesystem through udisks.
func createFormatted(t *testing.T, c *udisks.Client, password []byte, cipher vc.Cipher, fsType, label string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v.hc")
	err := vc.Create(path, vc.CreateOptions{Size: 64 << 20, Cipher: cipher},
		func([]byte) ([]byte, error) { return append([]byte(nil), password...), nil })
	if err != nil {
		t.Fatal(err)
	}
	res, err := Mount(Options{Path: path, Password: password, Backend: c, NoMount: true, NewVolume: true})
	if err != nil {
		t.Fatalf("unlock new volume: %v", err)
	}
	ferr := c.Format(res.Cleartext, fsType, udisks.FormatOptions{Label: label, TakeOwnership: fsType == "ext4"})
	if err := Close(c, res); err != nil {
		t.Fatalf("close after format: %v", err)
	}
	if ferr != nil {
		t.Fatalf("format %s: %v", fsType, ferr)
	}
	noLeftovers(t, c, path)
	return path
}

// TestCreateMountUnmountExt4 is the whole life of a ykVera volume, and checks
// that the kernel and the Go code agree on the encryption: what dm-crypt
// wrote must decrypt in Go.
func TestCreateMountUnmountExt4(t *testing.T) {
	c := client(t)
	password := []byte("integration-password")
	path := createFormatted(t, c, password, vc.AES, "ext4", "YKTEST")

	// The filesystem dm-crypt wrote decrypts in Go: ext4 magic at 1024+56.
	vol, err := vc.Open(path, 0, true, constantPassword(password))
	if err != nil {
		t.Fatal(err)
	}
	sb := make([]byte, 2048)
	vol.ReadAt(sb, 0)
	vol.Close()
	if magic := binary.LittleEndian.Uint16(sb[1024+56:]); magic != 0xef53 {
		t.Fatalf("no ext4 superblock in the Go-decrypted volume (magic %#x): kernel and Go disagree on XTS", magic)
	}

	res, err := Mount(Options{Path: path, Password: password, Backend: c})
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	t.Logf("mounted at %s (%s)", res.MountPoint, res.Cleartext)
	if !strings.Contains(res.MountPoint, "YKTEST") {
		t.Errorf("mount point %q does not carry the label", res.MountPoint)
	}
	file := filepath.Join(res.MountPoint, "hello.txt")
	if err := os.WriteFile(file, []byte("ciao"), 0o600); err != nil {
		t.Fatalf("write on the volume: %v", err)
	}

	// A second mount of the same file is refused.
	if _, err := Mount(Options{Path: path, Password: password, Backend: c}); err == nil ||
		!strings.Contains(err.Error(), "already open") {
		t.Fatalf("second mount: %v", err)
	}

	for _, target := range []string{path, res.MountPoint} {
		if _, err := Find(c, target); err != nil {
			t.Errorf("Find(%s): %v", target, err)
		}
	}
	vols, err := List(c)
	if err != nil || len(vols) != 1 || vols[0].IDType != "ext4" {
		t.Fatalf("List: %+v %v", vols, err)
	}

	v, _ := Find(c, path)
	if err := Unmount(c, v, false); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	noLeftovers(t, c, path)

	// The data survived and the volume is still read by Go and the kernel.
	res, err = Mount(Options{Path: path, Password: password, Backend: c, ReadOnly: true})
	if err != nil {
		t.Fatalf("remount read-only: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(res.MountPoint, "hello.txt"))
	if err != nil || string(got) != "ciao" {
		t.Fatalf("read back: %q %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(res.MountPoint, "x"), nil, 0o600); err == nil {
		t.Error("wrote to a read-only mount")
	}
	v, _ = Find(c, path)
	if !v.ReadOnly {
		t.Error("loop device not read-only")
	}
	if err := Unmount(c, v, false); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	noLeftovers(t, c, path)
}

// TestYubiKeyPasswordAndLegacyUpdate mounts with the password the YubiKey
// path derives (the response is fixed: no key in the container) and moves a
// v1 volume to v2.
func TestYubiKeyPasswordAndLegacyUpdate(t *testing.T) {
	c := client(t)
	response := []byte("0123456789abcdefghij")
	phrase := []byte("phrase")
	path := createFormatted(t, c, yk.LegacyPassword(response, phrase), vc.AES, "ext4", "LEGACY")

	res, err := Mount(Options{Path: path, Backend: c,
		PasswordFunc:       func([]byte) ([]byte, error) { return yk.Password(response, phrase), nil },
		LegacyPasswordFunc: func([]byte) ([]byte, error) { return yk.LegacyPassword(response, phrase), nil },
	})
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	if !res.Updated {
		t.Error("v1 volume not reported as updated")
	}
	v, _ := Find(c, path)
	if err := Unmount(c, v, false); err != nil {
		t.Fatal(err)
	}
	noLeftovers(t, c, path)

	// From now on the v2 password alone opens it, also in the kernel.
	res, err = Mount(Options{Path: path, Password: yk.Password(response, phrase), Backend: c})
	if err != nil {
		t.Fatalf("mount with v2: %v", err)
	}
	v, _ = Find(c, path)
	if err := Unmount(c, v, false); err != nil {
		t.Fatal(err)
	}
	noLeftovers(t, c, path)
}

// TestWrongPassword checks both paths: a YubiKey password stops in Go, a
// typed one reaches cryptsetup, whose answer must read as a wrong password.
func TestWrongPassword(t *testing.T) {
	c := client(t)
	path := createFormatted(t, c, []byte("right"), vc.AES, "ext4", "WRONG")

	_, err := Mount(Options{Path: path, Backend: c,
		PasswordFunc: func([]byte) ([]byte, error) { return []byte("wrong"), nil }})
	if !IsWrongPassword(err) {
		t.Fatalf("YubiKey path: %v", err)
	}

	_, err = Mount(Options{Path: path, Password: []byte("wrong"), Backend: c})
	if !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("typed password through udisks: %v (unlockError does not recognise this message)", err)
	}
	t.Logf("udisks says: %v", err)
	noLeftovers(t, c, path)
}

// TestStockVolumes mounts volumes made by VeraCrypt and TrueCrypt (from the
// cryptsetup test suite, FAT inside) with their typed password.
func TestStockVolumes(t *testing.T) {
	c := client(t)
	for _, name := range []string{"vc_1-sha512-xts-aes", "tc_5-ripemd160-xts-aes", "tc_4-ripemd160-xts-aes"} {
		t.Run(name, func(t *testing.T) {
			path := testdata(t, name)
			res, err := Mount(Options{Path: path, Password: []byte("aaaaaaaaaaaa"), Backend: c, ReadOnly: true})
			if err != nil {
				t.Fatalf("mount: %v", err)
			}
			if strings.HasPrefix(name, "tc_") != res.TrueCrypt {
				t.Errorf("TrueCrypt = %v", res.TrueCrypt)
			}
			v, err := Find(c, path)
			if err != nil {
				t.Fatal(err)
			}
			if v.IDType != "vfat" {
				t.Errorf("filesystem %q, want vfat", v.IDType)
			}
			if err := Unmount(c, v, false); err != nil {
				t.Fatal(err)
			}
			noLeftovers(t, c, path)
		})
	}
}

// TestPIM uses a non-default PIM end to end: Go header, udisks option.
func TestPIM(t *testing.T) {
	c := client(t)
	path := filepath.Join(t.TempDir(), "pim.hc")
	pw := []byte("pim-password")
	if err := vc.Create(path, vc.CreateOptions{Size: 8 << 20, PIM: 5, Quick: true},
		func([]byte) ([]byte, error) { return append([]byte(nil), pw...), nil }); err != nil {
		t.Fatal(err)
	}
	res, err := Mount(Options{Path: path, Password: pw, PIM: 5, Backend: c, NoMount: true, NewVolume: true})
	if err != nil {
		t.Fatalf("unlock with PIM: %v", err)
	}
	if err := Close(c, res); err != nil {
		t.Fatal(err)
	}
	noLeftovers(t, c, path)
}

// TestBusyUnmount keeps a process inside the mount point.
func TestBusyUnmount(t *testing.T) {
	c := client(t)
	path := createFormatted(t, c, []byte("busy"), vc.AES, "ext4", "BUSY")
	res, err := Mount(Options{Path: path, Password: []byte("busy"), Backend: c})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "60")
	cmd.Dir = res.MountPoint
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	v, _ := Find(c, path)
	start := time.Now()
	err = Unmount(c, v, false)
	if !errors.Is(err, ErrFilesOpen) {
		t.Fatalf("got %v, want ErrFilesOpen", err)
	}
	t.Logf("busy after %s: %v", time.Since(start).Round(time.Millisecond), err)
	procs := ProcessesUsing(res.MountPoint)
	if len(procs) == 0 || !strings.HasPrefix(procs[0], "sleep (") {
		t.Errorf("ProcessesUsing: %v", procs)
	}
	if _, err := Find(c, path); err != nil {
		t.Fatal("a busy volume was torn down")
	}

	cmd.Process.Kill()
	cmd.Wait()
	if err := Unmount(c, v, false); err != nil {
		t.Fatalf("unmount after the process left: %v", err)
	}
	noLeftovers(t, c, path)
}

// TestExfatFormat formats exFAT through udisks (mkfs.exfat). The mount is
// tried only where the kernel has exFAT: the WSL2 kernel does not.
func TestExfatFormat(t *testing.T) {
	c := client(t)
	path := createFormatted(t, c, []byte("exfat"), vc.AES, "exfat", "YKEX")
	vol, err := vc.Open(path, 0, true, constantPassword([]byte("exfat")))
	if err != nil {
		t.Fatal(err)
	}
	boot := make([]byte, 512)
	vol.ReadAt(boot, 0)
	vol.Close()
	if string(boot[3:11]) != "EXFAT   " {
		t.Fatalf("no exFAT boot sector: %q", boot[3:11])
	}
	if !kernelHas("exfat") {
		t.Skip("kernel without exFAT: format checked, mount skipped")
	}
	res, err := Mount(Options{Path: path, Password: []byte("exfat"), Backend: c})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := Find(c, path)
	if err := Unmount(c, v, false); err != nil {
		t.Fatal(err)
	}
	_ = res
	noLeftovers(t, c, path)
}

// TestCiphers unlocks Serpent and Twofish volumes where the kernel has them.
func TestCiphers(t *testing.T) {
	c := client(t)
	crypto, _ := os.ReadFile("/proc/crypto")
	for _, cipher := range []vc.Cipher{vc.Serpent, vc.Twofish} {
		t.Run(cipher.String(), func(t *testing.T) {
			name := strings.ToLower(cipher.String())
			if !bytes.Contains(crypto, []byte(name)) {
				t.Skipf("kernel without %s", name)
			}
			path := createFormatted(t, c, []byte("pw"), cipher, "ext4", "C")
			res, err := Mount(Options{Path: path, Password: []byte("pw"), Backend: c})
			if err != nil {
				t.Fatal(err)
			}
			v, _ := Find(c, path)
			if err := Unmount(c, v, false); err != nil {
				t.Fatal(err)
			}
			_ = res
			noLeftovers(t, c, path)
		})
	}
}

// TestWatchUdisks: unmounting only the filesystem, as the file manager's Eject does,
// closes the volume; ykVera's own Unmount and Watch do not trip on each other.
func TestWatchUdisks(t *testing.T) {
	c := client(t)
	oldGrace, oldPoll := watchGrace, watchPoll
	watchGrace, watchPoll = 500*time.Millisecond, 5*time.Second
	t.Cleanup(func() { watchGrace, watchPoll = oldGrace, oldPoll })
	start := func(t *testing.T, path string) (Result, chan error) {
		t.Helper()
		res, err := Mount(Options{Path: path, Password: []byte("aaaaaaaaaaaa"), Backend: c})
		if err != nil {
			t.Fatalf("mount: %v", err)
		}
		changes, stop, err := c.Changes()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(stop)
		done := make(chan error, 1)
		go func() { done <- Watch(c, res.Loop, path, changes) }()
		return res, done
	}
	wait := func(t *testing.T, done chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("watch: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("watch did not return")
		}
	}

	t.Run("eject", func(t *testing.T) {
		path := testdata(t, "vc_1-sha512-xts-aes")
		res, done := start(t, path)
		if err := c.Unmount(res.Cleartext, false); err != nil {
			t.Fatal(err)
		}
		wait(t, done)
		noLeftovers(t, c, path)
	})
	t.Run("unmount", func(t *testing.T) {
		path := testdata(t, "vc_1-sha512-xts-aes")
		_, done := start(t, path)
		v, err := Find(c, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := Unmount(c, v, false); err != nil {
			t.Fatalf("unmount with Watch running: %v", err)
		}
		wait(t, done)
		noLeftovers(t, c, path)
	})
}

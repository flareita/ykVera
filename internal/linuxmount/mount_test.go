// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package linuxmount

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"ykvera/internal/udisks"
	"ykvera/internal/vc"
	"ykvera/internal/yk"
)

const (
	loopPath  = dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/loop7")
	clearPath = dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/dm_2d3")
)

// fakeBackend records the udisks calls and lets a test inject failures.
type fakeBackend struct {
	calls      []string
	password   string
	unlockOpts udisks.UnlockOptions
	loopRO     bool

	noEncrypted  bool
	noFilesystem bool
	unlockErr    error
	mountErr     error
	busy         int // Unmount answers DeviceBusy this many times
	deleteErr    error
	volumes      []udisks.Volume
}

func (f *fakeBackend) log(s string) { f.calls = append(f.calls, s) }

func (f *fakeBackend) LoopSetup(path string, ro bool) (dbus.ObjectPath, error) {
	f.log("loop-setup")
	f.loopRO = ro
	return loopPath, nil
}
func (f *fakeBackend) LoopDelete(dbus.ObjectPath) error { f.log("loop-delete"); return f.deleteErr }
func (f *fakeBackend) WaitInterface(p dbus.ObjectPath, iface string, _ time.Duration) error {
	if (iface == udisks.Encrypted && f.noEncrypted) || (iface == udisks.Filesystem && f.noFilesystem) {
		return errors.New("timeout")
	}
	return nil
}
func (f *fakeBackend) Unlock(_ dbus.ObjectPath, pw []byte, opt udisks.UnlockOptions) (dbus.ObjectPath, error) {
	f.log("unlock")
	f.password, f.unlockOpts = string(pw), opt
	if f.unlockErr != nil {
		return "", f.unlockErr
	}
	return clearPath, nil
}
func (f *fakeBackend) Lock(dbus.ObjectPath) error { f.log("lock"); return nil }
func (f *fakeBackend) Format(_ dbus.ObjectPath, fs string, _ udisks.FormatOptions) error {
	f.log("format " + fs)
	return nil
}
func (f *fakeBackend) Mount(_ dbus.ObjectPath, ro bool) (string, error) {
	f.log("mount")
	if f.mountErr != nil {
		return "", f.mountErr
	}
	return "/media/u/YKVERA", nil
}
func (f *fakeBackend) Unmount(_ dbus.ObjectPath, force bool) error {
	f.log("unmount")
	if f.busy > 0 && !force {
		f.busy--
		return udisks.ErrDeviceBusy
	}
	return nil
}
func (f *fakeBackend) Volumes() ([]udisks.Volume, error) { return f.volumes, nil }

func (f *fakeBackend) sequence() string { return strings.Join(f.calls, ",") }

func newVolume(t *testing.T, password string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v.hc")
	err := vc.Create(path, vc.CreateOptions{Size: 2*vc.HeaderGroupSize + vc.MinDataSize, PIM: 1, Quick: true},
		func([]byte) ([]byte, error) { return []byte(password), nil })
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMain(m *testing.M) {
	probeTimeout = 10 * time.Millisecond
	unmountDelay = time.Millisecond
	watchGrace = time.Millisecond
	watchPoll = time.Millisecond
	os.Exit(m.Run())
}

func TestMountTypedPassword(t *testing.T) {
	path := newVolume(t, "correct horse")
	b := &fakeBackend{}
	res, err := Mount(Options{Path: path, Password: []byte("correct horse"), PIM: 1, Backend: b})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.sequence(); got != "loop-setup,unlock,mount" {
		t.Fatalf("calls: %s", got)
	}
	if b.password != "correct horse" || b.unlockOpts.PIM != 1 || b.unlockOpts.ReadOnly {
		t.Fatalf("unlock got %q %+v", b.password, b.unlockOpts)
	}
	if res.MountPoint != "/media/u/YKVERA" || res.Loop != loopPath || res.Cleartext != clearPath {
		t.Fatalf("result %+v", res)
	}
}

func TestMountReadOnly(t *testing.T) {
	path := newVolume(t, "pw")
	b := &fakeBackend{}
	if _, err := Mount(Options{Path: path, Password: []byte("pw"), PIM: 1, ReadOnly: true, Backend: b}); err != nil {
		t.Fatal(err)
	}
	if !b.loopRO || !b.unlockOpts.ReadOnly {
		t.Fatal("read-only not passed to udisks")
	}
}

func TestMountYubiKeyWrongPasswordStopsBeforeUdisks(t *testing.T) {
	path := newVolume(t, "right")
	b := &fakeBackend{}
	_, err := Mount(Options{Path: path, PIM: 1, Backend: b,
		PasswordFunc: func([]byte) ([]byte, error) { return []byte("wrong"), nil }})
	if !IsWrongPassword(err) {
		t.Fatalf("got %v", err)
	}
	if len(b.calls) != 0 {
		t.Fatalf("udisks was called: %s", b.sequence())
	}
}

func TestMountTypedPasswordUnknownToGoTriesUdisks(t *testing.T) {
	path := newVolume(t, "right")
	b := &fakeBackend{unlockErr: &udisks.Error{Message: "unlock: Failed to activate device: Operation not permitted"}}
	_, err := Mount(Options{Path: path, Password: []byte("other"), PIM: 1, Backend: b})
	if !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("got %v", err)
	}
	if got := b.sequence(); got != "loop-setup,unlock,loop-delete" {
		t.Fatalf("calls: %s", got)
	}
}

func TestMountFailuresTearDown(t *testing.T) {
	path := newVolume(t, "pw")
	for _, tc := range []struct {
		name  string
		b     *fakeBackend
		want  error
		calls string
	}{
		{"no encrypted interface", &fakeBackend{noEncrypted: true}, ErrNoUnlock, "loop-setup,loop-delete"},
		{"no filesystem", &fakeBackend{noFilesystem: true}, ErrNoFilesystem, "loop-setup,unlock,lock,loop-delete"},
		{"not authorized", &fakeBackend{mountErr: udisks.ErrNotAuthorized}, udisks.ErrNotAuthorized, "loop-setup,unlock,mount,lock,loop-delete"},
	} {
		_, err := Mount(Options{Path: path, Password: []byte("pw"), PIM: 1, Backend: tc.b})
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
		if got := tc.b.sequence(); got != tc.calls {
			t.Errorf("%s: calls %s, want %s", tc.name, got, tc.calls)
		}
	}
}

func TestMountNoMount(t *testing.T) {
	path := newVolume(t, "pw")
	b := &fakeBackend{}
	res, err := Mount(Options{Path: path, Password: []byte("pw"), PIM: 1, Backend: b, NoMount: true, NewVolume: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.MountPoint != "" || b.sequence() != "loop-setup,unlock" {
		t.Fatalf("result %+v, calls %s", res, b.sequence())
	}
	if err := Close(b, res); err != nil {
		t.Fatal(err)
	}
	if got := b.sequence(); got != "loop-setup,unlock,lock,loop-delete" {
		t.Fatalf("calls: %s", got)
	}
}

func TestMountAlreadyOpen(t *testing.T) {
	path := newVolume(t, "pw")
	b := &fakeBackend{volumes: []udisks.Volume{{
		Loop: loopPath, BackingFile: path, SetupByUID: uint32(os.Getuid()),
		Cleartext: clearPath, MountPoints: []string{"/media/u/X"},
	}}}
	_, err := Mount(Options{Path: path, Password: []byte("pw"), PIM: 1, Backend: b})
	if err == nil || !strings.Contains(err.Error(), "already open at /media/u/X") {
		t.Fatalf("got %v", err)
	}
}

func TestMountLegacyUpdated(t *testing.T) {
	response := []byte("01234567890123456789")
	phrase := []byte("phrase")
	path := newVolume(t, string(yk.LegacyPassword(response, phrase)))
	v2 := func([]byte) ([]byte, error) { return yk.Password(response, phrase), nil }
	v1 := func([]byte) ([]byte, error) { return yk.LegacyPassword(response, phrase), nil }

	b := &fakeBackend{}
	res, err := Mount(Options{Path: path, PIM: 1, Backend: b, PasswordFunc: v2, LegacyPasswordFunc: v1})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Updated || res.Legacy || b.password != string(yk.Password(response, phrase)) {
		t.Fatalf("result %+v, unlock password %q", res, b.password)
	}
	vol, err := vc.Open(path, 1, true, v2)
	if err != nil {
		t.Fatalf("volume not moved to v2: %v", err)
	}
	vol.Close()
}

func TestMountLegacyReadOnlyKeepsV1(t *testing.T) {
	response := []byte("01234567890123456789")
	phrase := []byte("phrase")
	legacy := string(yk.LegacyPassword(response, phrase))
	path := newVolume(t, legacy)
	b := &fakeBackend{}
	res, err := Mount(Options{Path: path, PIM: 1, ReadOnly: true, Backend: b,
		PasswordFunc:       func([]byte) ([]byte, error) { return yk.Password(response, phrase), nil },
		LegacyPasswordFunc: func([]byte) ([]byte, error) { return []byte(legacy), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated || !res.Legacy || b.password != legacy {
		t.Fatalf("result %+v, unlock password %q", res, b.password)
	}
}

func TestUnmount(t *testing.T) {
	v := udisks.Volume{Loop: loopPath, Cleartext: clearPath, MountPoints: []string{"/media/u/X"}}

	b := &fakeBackend{busy: 2}
	if err := Unmount(b, v, false); err != nil {
		t.Fatal(err)
	}
	if got := b.sequence(); got != "unmount,unmount,unmount,lock,loop-delete" {
		t.Fatalf("calls: %s", got)
	}

	b = &fakeBackend{busy: 100}
	if err := Unmount(b, v, false); !errors.Is(err, ErrFilesOpen) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(b.sequence(), "lock") {
		t.Fatalf("locked a busy volume: %s", b.sequence())
	}

	// The loop device was detached by someone else before Delete.
	b = &fakeBackend{deleteErr: errors.New("no such object")}
	if err := Unmount(b, v, true); err != nil {
		t.Fatalf("got %v", err)
	}
}

func TestFindAndList(t *testing.T) {
	uid := uint32(os.Getuid())
	b := &fakeBackend{volumes: []udisks.Volume{
		{Loop: "/l0", LoopDevice: "/dev/loop0", BackingFile: "/data/a.hc", SetupByUID: uid, Cleartext: "/c0", CleartextDevice: "/dev/dm-0", MountPoints: []string{"/media/u/A"}},
		{Loop: "/l1", LoopDevice: "/dev/loop1", BackingFile: "/data/b.hc", SetupByUID: uid + 1, Cleartext: "/c1"},
		{Loop: "/l2", LoopDevice: "/dev/loop2", BackingFile: "/data/c.hc", SetupByUID: uid},
	}}
	vols, err := List(b)
	if err != nil || len(vols) != 1 || vols[0].Loop != "/l0" {
		t.Fatalf("List: %+v %v", vols, err)
	}
	for _, target := range []string{"/data/a.hc", "/media/u/A", "/dev/loop0", "/dev/dm-0", "/media/u/A/"} {
		if v, err := Find(b, target); err != nil || v.Loop != "/l0" {
			t.Errorf("Find(%s): %+v %v", target, v, err)
		}
	}
	if _, err := Find(b, "/data/b.hc"); err == nil {
		t.Error("found another user's volume")
	}
}

func TestProcessesUsing(t *testing.T) {
	proc := t.TempDir()
	mk := func(pid, comm, cwd string, fds ...string) {
		dir := filepath.Join(proc, pid)
		os.MkdirAll(filepath.Join(dir, "fd"), 0o755)
		os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644)
		os.Symlink(cwd, filepath.Join(dir, "cwd"))
		for i, target := range fds {
			os.Symlink(target, filepath.Join(dir, "fd", string(rune('0'+i))))
		}
	}
	mk("10", "bash", "/media/u/X/docs")
	mk("11", "vim", "/home/u", "/dev/pts/0", "/media/u/X/notes.txt")
	mk("12", "cat", "/home/u", "/media/u/XY/file")
	mk("13", "rm", "/home/u", "/media/u/X/gone (deleted)")
	got := strings.Join(processesUsing(proc, "/media/u/X"), ",")
	if got != "bash (10),rm (13),vim (11)" {
		t.Fatalf("got %s", got)
	}
}

func TestDiscardNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.hc")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("format failed")
	err := DiscardNew(path, cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "was not created") {
		t.Fatalf("DiscardNew: %v", err)
	}
	if _, serr := os.Stat(path); !os.IsNotExist(serr) {
		t.Fatalf("file still there: %v", serr)
	}
	err = DiscardNew(path, cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "could not be removed") {
		t.Fatalf("DiscardNew on a missing file: %v", err)
	}
}

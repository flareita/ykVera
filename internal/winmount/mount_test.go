// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winmount

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ykvera/internal/vc"
	"ykvera/internal/winioctl"
	"ykvera/internal/yk"
)

type fakeDriver struct {
	mounted   winioctl.MountOptions
	unmounted int
	forced    bool
	volumes   []winioctl.Volume
	mountErr  error

	unmountErrs  []error
	unmountCalls int
}

func (f *fakeDriver) Mount(opts winioctl.MountOptions) (winioctl.MountResult, error) {
	f.mounted = opts
	f.mounted.Password = append([]byte(nil), opts.Password...)
	if f.mountErr != nil {
		return winioctl.MountResult{}, f.mountErr
	}
	return winioctl.MountResult{DriveNo: opts.DriveNo}, nil
}

func (f *fakeDriver) Unmount(driveNo int, force bool) error {
	f.unmounted = driveNo
	f.forced = force
	f.unmountCalls++
	if len(f.unmountErrs) > 0 {
		err := f.unmountErrs[0]
		f.unmountErrs = f.unmountErrs[1:]
		return err
	}
	return nil
}

func (f *fakeDriver) List() ([]winioctl.Volume, error) {
	return f.volumes, nil
}

func volumeFile(t *testing.T) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.hc")
	salt := bytes.Repeat([]byte{0x42}, 64)
	if err := os.WriteFile(path, append(salt, bytes.Repeat([]byte{0x00}, 512)...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, salt
}

func TestMountAutoDrive(t *testing.T) {
	path, salt := volumeFile(t)
	driver := &fakeDriver{
		volumes: []winioctl.Volume{
			{DriveNo: 0}, {DriveNo: 1}, {DriveNo: 2},
		},
	}
	var gotSalt []byte
	const expectedPassword = "40-characters-of-hex-response"

	result, err := Mount(Options{
		Path:     path,
		PIM:      17,
		DriveNo:  -1,
		ReadOnly: true,
		Label:    "Vault",
		Driver:   driver,
		PasswordFunc: func(got []byte) ([]byte, error) {
			gotSalt = append([]byte(nil), got...)
			return []byte(expectedPassword), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DriveNo != 3 || result.DriveLetter != "D:" {
		t.Errorf("result = %+v", result)
	}
	if !bytes.Equal(gotSalt, salt) {
		t.Errorf("challenge salt = %x, want %x", gotSalt, salt)
	}
	if driver.mounted.Path != path || driver.mounted.PIM != 17 || driver.mounted.DriveNo != 3 ||
		!driver.mounted.ReadOnly || driver.mounted.Label != "Vault" {
		t.Errorf("mount options = %+v", driver.mounted)
	}
	if string(driver.mounted.Password) != expectedPassword {
		t.Errorf("driver password = %q", driver.mounted.Password)
	}
}

func TestMountExplicitDrive(t *testing.T) {
	path, _ := volumeFile(t)
	driver := &fakeDriver{}

	result, err := Mount(Options{
		Path:         path,
		DriveNo:      9,
		PasswordFunc: func([]byte) ([]byte, error) { return []byte("pw"), nil },
		Driver:       driver,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DriveNo != 9 || result.DriveLetter != "J:" {
		t.Errorf("result = %+v", result)
	}
	if driver.mounted.DriveNo != 9 {
		t.Errorf("driver drive = %d", driver.mounted.DriveNo)
	}
}

func TestMountUpdatesLegacyHeaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	phrase := []byte("pin")
	const pim = 1
	response := func(salt []byte) []byte {
		sum := sha1.Sum(salt)
		return sum[:20]
	}
	v1 := func(salt []byte) ([]byte, error) { return yk.LegacyPassword(response(salt), phrase), nil }
	v2 := func(salt []byte) ([]byte, error) { return yk.Password(response(salt), phrase), nil }

	if err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, v1); err != nil {
		t.Fatal(err)
	}

	driver := &fakeDriver{}
	result, err := Mount(Options{
		Path:               path,
		PIM:                pim,
		DriveNo:            4,
		Driver:             driver,
		PasswordFunc:       v2,
		LegacyPasswordFunc: v1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Updated || result.Legacy {
		t.Fatalf("result = %+v", result)
	}

	salt, err := ReadSalt(path)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := v2(salt)
	if !bytes.Equal(driver.mounted.Password, want) {
		t.Errorf("driver password = %q, want v2", driver.mounted.Password)
	}
	if _, err := vc.Open(path, pim, true, v1); !errors.Is(err, vc.ErrBadHeader) {
		t.Errorf("legacy password after update: %v", err)
	}
	vol, err := vc.Open(path, pim, true, v2)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
}

func TestMountReadOnlyKeepsLegacyFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.hc")
	phrase := []byte("pin")
	const pim = 1
	response := func(salt []byte) []byte {
		sum := sha1.Sum(salt)
		return sum[:20]
	}
	v1 := func(salt []byte) ([]byte, error) { return yk.LegacyPassword(response(salt), phrase), nil }
	v2 := func(salt []byte) ([]byte, error) { return yk.Password(response(salt), phrase), nil }

	if err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, v1); err != nil {
		t.Fatal(err)
	}

	driver := &fakeDriver{}
	result, err := Mount(Options{
		Path:               path,
		PIM:                pim,
		ReadOnly:           true,
		DriveNo:            4,
		Driver:             driver,
		PasswordFunc:       v2,
		LegacyPasswordFunc: v1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Legacy || result.Updated {
		t.Fatalf("result = %+v", result)
	}
	vol, err := vc.Open(path, pim, true, v1)
	if err != nil {
		t.Fatalf("legacy volume changed by a read-only mount: %v", err)
	}
	vol.Close()
}

func TestMountWithPassword(t *testing.T) {
	path, _ := volumeFile(t)
	driver := &fakeDriver{}

	result, err := Mount(Options{
		Path:     path,
		Password: []byte("direct-password"),
		DriveNo:  4,
		Driver:   driver,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.DriveNo != 4 || string(driver.mounted.Password) != "direct-password" {
		t.Errorf("result=%+v password=%q", result, driver.mounted.Password)
	}
}

func TestMountErrors(t *testing.T) {
	path, _ := volumeFile(t)
	driver := &fakeDriver{}

	cases := []struct {
		name string
		opts Options
	}{
		{"empty path", Options{Driver: driver, PasswordFunc: func([]byte) ([]byte, error) { return nil, nil }}},
		{"nil password func", Options{Path: path, Driver: driver}},
		{"nil driver", Options{Path: path, PasswordFunc: func([]byte) ([]byte, error) { return nil, nil }}},
	}
	for _, c := range cases {
		if _, err := Mount(c.opts); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}

	if _, err := Mount(Options{
		Path:         filepath.Join(t.TempDir(), "missing"),
		PasswordFunc: func([]byte) ([]byte, error) { return nil, nil },
		Driver:       driver,
	}); err == nil {
		t.Error("missing file: expected error")
	}

	short := filepath.Join(t.TempDir(), "short")
	if err := os.WriteFile(short, []byte("too short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Mount(Options{
		Path:         short,
		PasswordFunc: func([]byte) ([]byte, error) { return nil, nil },
		Driver:       driver,
	}); err == nil {
		t.Error("short file: expected error")
	}

	if _, err := Mount(Options{
		Path:         path,
		PasswordFunc: func([]byte) ([]byte, error) { return nil, errors.New("no key") },
		Driver:       driver,
	}); err == nil {
		t.Error("password error: expected error")
	}
}

func TestNoFreeDrive(t *testing.T) {
	var volumes []winioctl.Volume
	for i := 0; i < 26; i++ {
		volumes = append(volumes, winioctl.Volume{DriveNo: i})
	}
	if _, err := nextFreeDrive(&fakeDriver{volumes: volumes}); err == nil {
		t.Fatal("expected no free drive error")
	}
}

func TestUnmountAndList(t *testing.T) {
	driver := &fakeDriver{volumes: []winioctl.Volume{{DriveNo: 4}}}
	if err := Unmount(driver, 4, true); err != nil {
		t.Fatal(err)
	}
	if driver.unmounted != 4 || !driver.forced {
		t.Errorf("unmount = %d force=%v", driver.unmounted, driver.forced)
	}
	vols, err := List(driver)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 1 || vols[0].DriveNo != 4 {
		t.Errorf("volumes = %+v", vols)
	}
}

func fastUnmountRetries(t *testing.T, retries int) {
	t.Helper()
	oldRetries, oldDelay := unmountRetries, unmountRetryDelay
	unmountRetries, unmountRetryDelay = retries, 0
	t.Cleanup(func() { unmountRetries, unmountRetryDelay = oldRetries, oldDelay })
}

func TestUnmountRetriesWhileFilesOpen(t *testing.T) {
	fastUnmountRetries(t, 5)
	driver := &fakeDriver{unmountErrs: []error{winioctl.ErrFilesOpen, winioctl.ErrFilesOpen}}
	if err := Unmount(driver, 4, false); err != nil {
		t.Fatal(err)
	}
	if driver.unmountCalls != 3 || driver.forced {
		t.Errorf("calls = %d forced=%v", driver.unmountCalls, driver.forced)
	}
}

func TestUnmountGivesUpWhileFilesOpen(t *testing.T) {
	fastUnmountRetries(t, 2)
	errs := []error{winioctl.ErrFilesOpen, winioctl.ErrFilesOpen, winioctl.ErrFilesOpen, nil}
	driver := &fakeDriver{unmountErrs: errs}
	if err := Unmount(driver, 4, false); !errors.Is(err, winioctl.ErrFilesOpen) {
		t.Fatalf("err = %v, want ErrFilesOpen", err)
	}
	if driver.unmountCalls != 3 {
		t.Errorf("calls = %d, want 3", driver.unmountCalls)
	}
}

func TestUnmountDoesNotRetryOtherErrors(t *testing.T) {
	fastUnmountRetries(t, 5)
	driver := &fakeDriver{unmountErrs: []error{winioctl.ErrNotMounted}}
	if err := Unmount(driver, 4, false); !errors.Is(err, winioctl.ErrNotMounted) {
		t.Fatalf("err = %v", err)
	}
	if driver.unmountCalls != 1 {
		t.Errorf("calls = %d, want 1", driver.unmountCalls)
	}
}

// The bundled VeraCrypt 1.26 driver has no TrueCrypt mode: a TrueCrypt
// volume opened with its password must be refused before the driver, with
// the conversion as the way out. A VeraCrypt volume still reaches the driver.
func TestMountRefusesTrueCryptVolume(t *testing.T) {
	const password = "aaaaaaaaaaaa" // cryptsetup fixtures, see internal/vc/testdata
	for _, tc := range []struct {
		path      string
		trueCrypt bool
	}{
		{"../vc/testdata/tc_5-ripemd160-xts-aes", true},
		{"../vc/testdata/tc_4-ripemd160-xts-aes", true},
		{"../vc/testdata/vc_1-sha512-xts-aes", false},
	} {
		t.Run(filepath.Base(tc.path), func(t *testing.T) {
			driver := &fakeDriver{}
			_, err := Mount(Options{Path: tc.path, Password: []byte(password), DriveNo: 5, ReadOnly: true, Driver: driver})
			if tc.trueCrypt {
				if !errors.Is(err, ErrTrueCrypt) {
					t.Fatalf("err = %v, want ErrTrueCrypt", err)
				}
				if driver.mounted.Path != "" {
					t.Fatal("the driver was asked to mount a TrueCrypt volume")
				}
				return
			}
			if err != nil || driver.mounted.Path != tc.path {
				t.Fatalf("err = %v, driver path %q", err, driver.mounted.Path)
			}
		})
	}
}

// macVolume creates a VeraCrypt volume whose decrypted data starts with head.
func macVolume(t *testing.T, password string, head []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mac.hc")
	fn := constantPassword([]byte(password))
	if err := vc.Create(path, vc.CreateOptions{Size: 2*vc.HeaderGroupSize + vc.MinDataSize, Quick: true}, fn); err != nil {
		t.Fatal(err)
	}
	vol, err := vc.Open(path, 0, false, fn)
	if err != nil {
		t.Fatal(err)
	}
	defer vol.Close()
	if _, err := vol.WriteAt(head, 0); err != nil {
		t.Fatal(err)
	}
	return path
}

func hfsPlusHead() []byte {
	head := make([]byte, 4096)
	copy(head[1024:], "H+\x00\x04")
	return head
}

func apfsHead() []byte {
	head := make([]byte, 4096)
	copy(head[32:], "NXSB")
	return head
}

func TestMacFilesystem(t *testing.T) {
	hfsx := make([]byte, 4096)
	copy(hfsx[1024:], "HX\x00\x05")
	wrongVersion := make([]byte, 4096)
	copy(wrongVersion[1024:], "H+\x00\x05")
	exfat := make([]byte, 4096)
	copy(exfat[3:], "EXFAT   ")
	for _, tc := range []struct {
		name string
		head []byte
		want string
	}{
		{"hfs+", hfsPlusHead(), "HFS+"},
		{"hfsx", hfsx, "HFS+"},
		{"apfs", apfsHead(), "APFS"},
		{"hfs+ with a wrong version", wrongVersion, ""},
		{"exfat", exfat, ""},
		{"zeros", make([]byte, 4096), ""},
		{"short", []byte("H+"), ""},
	} {
		if got := MacFilesystem(tc.head); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Windows cannot read HFS+ or APFS and offers to format the disk: such a
// volume is mounted read-only, whatever was asked.
func TestMountMacFilesystemReadOnly(t *testing.T) {
	const password = "correct horse battery staple"
	for _, tc := range []struct {
		name string
		head []byte
		want string
	}{
		{"hfs+", hfsPlusHead(), "HFS+"},
		{"apfs", apfsHead(), "APFS"},
		{"other", make([]byte, 4096), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := macVolume(t, password, tc.head)
			driver := &fakeDriver{}
			result, err := Mount(Options{Path: path, Password: []byte(password), DriveNo: 5, Driver: driver})
			if err != nil {
				t.Fatal(err)
			}
			mac := tc.want != ""
			if result.MacFilesystem != tc.want || driver.mounted.ReadOnly != mac || result.ReadOnly != mac {
				t.Fatalf("fs %q, driver read-only %v, result read-only %v", result.MacFilesystem, driver.mounted.ReadOnly, result.ReadOnly)
			}
		})
	}
}

// The check also runs when the YubiKey derives the password.
func TestMountMacFilesystemWithPasswordFunc(t *testing.T) {
	const password = "derived password"
	path := macVolume(t, password, hfsPlusHead())
	driver := &fakeDriver{}
	result, err := Mount(Options{
		Path:         path,
		PasswordFunc: func([]byte) ([]byte, error) { return []byte(password), nil },
		DriveNo:      5,
		Driver:       driver,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.MacFilesystem != "HFS+" || !driver.mounted.ReadOnly {
		t.Fatalf("fs %q, read-only %v", result.MacFilesystem, driver.mounted.ReadOnly)
	}
}

// Create mounts a fresh volume to format it: no content check, no forced
// read-only.
func TestMountNewVolumeSkipsChecks(t *testing.T) {
	const password = "correct horse battery staple"
	path := macVolume(t, password, hfsPlusHead())
	driver := &fakeDriver{}
	result, err := Mount(Options{Path: path, Password: []byte(password), DriveNo: 5, Driver: driver, NewVolume: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.MacFilesystem != "" || driver.mounted.ReadOnly {
		t.Fatal("a new volume was inspected")
	}
}

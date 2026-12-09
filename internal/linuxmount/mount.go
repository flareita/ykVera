// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Package linuxmount mounts VeraCrypt volumes on Linux through udisks2: a
// loop device for the file, dm-crypt in the kernel for the encryption
// (cryptsetup's TCRYPT mode, unlocked by udisks) and a mount under
// /media/$USER. There is no FUSE and no background process; the volume stays
// mounted until it is unmounted.
//
// The password helpers (YubiKey unlocker, typed password checks, salt) are
// shared with the Windows port, in internal/winmount, which has no
// Windows-only code in those files.
package linuxmount

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"ykvera/internal/udisks"
	"ykvera/internal/vc"
	"ykvera/internal/winmount"
)

// Backend is implemented by *udisks.Client and by test fakes.
type Backend interface {
	LoopSetup(path string, readOnly bool) (dbus.ObjectPath, error)
	LoopDelete(loop dbus.ObjectPath) error
	WaitInterface(path dbus.ObjectPath, iface string, timeout time.Duration) error
	Unlock(block dbus.ObjectPath, password []byte, opt udisks.UnlockOptions) (dbus.ObjectPath, error)
	Lock(block dbus.ObjectPath) error
	Format(block dbus.ObjectPath, fsType string, opt udisks.FormatOptions) error
	Mount(block dbus.ObjectPath, readOnly bool) (string, error)
	Unmount(block dbus.ObjectPath, force bool) error
	Volumes() ([]udisks.Volume, error)
}

// PasswordFunc derives the VeraCrypt password from the volume salt.
type PasswordFunc = winmount.PasswordFunc

// Options are the inputs for Mount.
type Options struct {
	Path               string
	Password           []byte // typed VeraCrypt password; replaces PasswordFunc
	PasswordFunc       PasswordFunc
	LegacyPasswordFunc PasswordFunc
	PIM                int
	ReadOnly           bool
	Backend            Backend
	// NoMount unlocks the volume without mounting it: Create formats it.
	NoMount bool
	// NewVolume skips the content checks: the volume holds no filesystem yet.
	NewVolume bool
}

// Result describes a mounted (or, with NoMount, unlocked) volume.
type Result struct {
	Loop       dbus.ObjectPath
	Cleartext  dbus.ObjectPath
	MountPoint string // "" with NoMount
	Updated    bool   // the volume was moved from password format v1 to v2
	Legacy     bool   // only the v1 password opened it (read-only mount)
	TrueCrypt  bool
	ReadOnly   bool
}

// Timeouts for udisks to probe a new device; vars so tests can shorten them.
var (
	probeTimeout   = 10 * time.Second
	unmountRetries = 10
	unmountDelay   = 200 * time.Millisecond
)

// ErrWrongPassword means udisks could not unlock the volume with the password.
var ErrWrongPassword = errors.New("the password did not unlock the volume (wrong YubiKey, passphrase, password or PIM)")

// TcryptConf is the file that makes udisks offer TCRYPT (VeraCrypt and
// TrueCrypt) unlock on devices with unknown content. udisks checks only that
// it exists; distributions do not ship it.
const TcryptConf = "/etc/udisks2/tcrypt.conf"

// TcryptEnabled reports whether TcryptConf exists.
func TcryptEnabled() bool {
	_, err := os.Stat(TcryptConf)
	return err == nil
}

// LoopRuleName, LoopRulePath and LoopRule are the udev rule in platform/linux
// that hides loop devices of unknown content from the desktop's automounter.
// With TcryptConf, gvfs sees each one as a VeraCrypt volume and asks for its
// password while ykVera unlocks it, and one of the two unlocks fails.
// udisks still unlocks the device for ykVera.
const (
	LoopRuleName = "90-ykvera-loop.rules"
	LoopRulePath = "/etc/udev/rules.d/" + LoopRuleName
	LoopRule     = `# ykVera: keep the desktop's automounter away from loop devices of unknown
# content (possible VeraCrypt volumes): ykVera unlocks them itself.
ACTION=="add|change", SUBSYSTEM=="block", KERNEL=="loop[0-9]*", TEST=="loop/backing_file", ENV{ID_FS_USAGE}=="", ENV{UDISKS_IGNORE}="1"
`
)

// LoopRuleInstalled reports whether LoopRulePath exists.
func LoopRuleInstalled() bool {
	_, err := os.Stat(LoopRulePath)
	return err == nil
}

// ErrNoUnlock means udisks did not offer to unlock the loop device.
var ErrNoUnlock = errors.New("udisks did not offer to unlock this file as a VeraCrypt volume")

// noUnlockError explains ErrNoUnlock: almost always the missing TcryptConf,
// or a udisksd started before it existed.
func noUnlockError(err error) error {
	if !TcryptEnabled() {
		return fmt.Errorf("%w: udisks tries VeraCrypt only when %s exists. Create it once with:\n  sudo touch %s\nthen restart udisks: sudo systemctl restart udisks2", ErrNoUnlock, TcryptConf, TcryptConf)
	}
	return fmt.Errorf("%w: if %s was created after udisks started, restart udisks (sudo systemctl restart udisks2) or the computer: %v", ErrNoUnlock, TcryptConf, err)
}

// ErrNoFilesystem means the volume unlocked but holds no filesystem Linux knows.
var ErrNoFilesystem = errors.New("the volume unlocked, but it holds no filesystem Linux can mount: it was created without one, or it uses one Linux lacks, such as APFS")

// DiscardNew removes path, a volume Create has just written but that could
// not be formatted, and adds to err what became of the file. A volume
// without a filesystem would only fail later, at mount.
func DiscardNew(path string, err error) error {
	if rerr := os.Remove(path); rerr != nil {
		return fmt.Errorf("%w\n%s was created without a filesystem and could not be removed: %v", err, path, rerr)
	}
	return fmt.Errorf("%w\n%s was not created", err, path)
}

// IsWrongPassword reports whether err means the password did not open the
// volume, from the header code (vc) or from udisks.
func IsWrongPassword(err error) bool {
	return errors.Is(err, vc.ErrBadHeader) || errors.Is(err, ErrWrongPassword)
}

// NoYubiKeyHint explains a rejected typed password: the volume may need the key.
func NoYubiKeyHint(err error) error {
	if IsWrongPassword(err) {
		return fmt.Errorf("%w; it was tried as a plain VeraCrypt password: if the volume uses a YubiKey, unlock it with the YubiKey instead", err)
	}
	return err
}

// YubiKeyHint adds hint to an error from an unlock with the YubiKey when the
// header did not decrypt: the volume may still use a typed VeraCrypt password.
func YubiKeyHint(err error, hint string) error {
	if hint != "" && IsWrongPassword(err) {
		return fmt.Errorf("%w. %s", err, hint)
	}
	return err
}

// Mount derives the password, checks the header in Go and mounts the volume
// through udisks. A writable volume that only the legacy (v1) password opens
// is moved to v2 first.
func Mount(opts Options) (Result, error) {
	if opts.Path == "" {
		return Result{}, errors.New("linuxmount: empty volume path")
	}
	if opts.Backend == nil {
		return Result{}, errors.New("linuxmount: nil backend")
	}
	abs, err := filepath.Abs(opts.Path)
	if err != nil {
		return Result{}, err
	}
	opts.Path = abs
	if v, err := Find(opts.Backend, abs); err == nil {
		where := v.LoopDevice
		if len(v.MountPoints) > 0 {
			where = v.MountPoints[0]
		}
		return Result{}, fmt.Errorf("%s is already open at %s", abs, where)
	}

	var password []byte
	var res Result
	fromKey := false
	switch {
	case len(opts.Password) > 0:
		password = append([]byte(nil), opts.Password...)
	case opts.PasswordFunc != nil:
		fromKey = true
		salt, err := winmount.ReadSalt(abs)
		if err != nil {
			return Result{}, err
		}
		password, err = opts.PasswordFunc(salt)
		if err != nil {
			return Result{}, fmt.Errorf("linuxmount: derive password: %w", err)
		}
		if opts.LegacyPasswordFunc != nil {
			password, res.Updated, res.Legacy, err = resolveFormat(opts, salt, password)
			if err != nil {
				clear(password)
				return Result{}, err
			}
		}
	default:
		return Result{}, errors.New("linuxmount: no password or password function")
	}
	defer clear(password)

	// Open the header in Go first: it gives a clear "wrong password" before
	// udisks, and tells TrueCrypt volumes apart. A YubiKey password always
	// belongs to a volume Go can open; a typed password may belong to a format
	// only cryptsetup knows (Whirlpool, ...), so udisks decides then.
	vol, err := vc.Open(abs, opts.PIM, true, constantPassword(password))
	switch {
	case err == nil:
		res.TrueCrypt = vol.TrueCrypt()
		vol.Close()
	case errors.Is(err, vc.ErrBadHeader) && fromKey:
		return Result{}, err
	case errors.Is(err, vc.ErrBadHeader):
	default:
		return Result{}, err
	}

	res.ReadOnly = opts.ReadOnly
	if err := attach(opts, password, &res); err != nil {
		return Result{}, err
	}
	return res, nil
}

// attach sets up the loop device, unlocks it and mounts the filesystem. On
// failure everything it set up is torn down again.
func attach(opts Options, password []byte, res *Result) (err error) {
	b := opts.Backend
	loop, err := b.LoopSetup(opts.Path, opts.ReadOnly)
	if err != nil {
		return err
	}
	res.Loop = loop
	defer func() {
		if err != nil {
			teardown(b, res.Loop, res.Cleartext)
			res.Loop, res.Cleartext = "", ""
		}
	}()

	if err := b.WaitInterface(loop, udisks.Encrypted, probeTimeout); err != nil {
		return noUnlockError(err)
	}
	cleartext, err := b.Unlock(loop, password, udisks.UnlockOptions{PIM: opts.PIM, ReadOnly: opts.ReadOnly})
	if err != nil {
		return unlockError(err)
	}
	res.Cleartext = cleartext
	// No autoclear: the kernel would detach the loop device while udisks
	// still handles Lock, and Loop.Delete on the vanished object crashes
	// udisksd 2.10. ykVera always deletes the loop device itself.

	if opts.NoMount {
		return nil
	}
	if err := b.WaitInterface(cleartext, udisks.Filesystem, probeTimeout); err != nil {
		if opts.NewVolume {
			return err
		}
		return ErrNoFilesystem
	}
	mp, err := b.Mount(cleartext, opts.ReadOnly)
	if err != nil {
		return err
	}
	res.MountPoint = mp
	return nil
}

// unlockError recognises a rejected password in the cryptsetup message udisks
// passes on: TCRYPT has no "wrong password" code, the header just does not
// decrypt.
func unlockError(err error) error {
	var ue *udisks.Error
	if errors.As(err, &ue) {
		m := strings.ToLower(ue.Message)
		if strings.Contains(m, "operation not permitted") || strings.Contains(m, "incorrect passphrase") ||
			strings.Contains(m, "no key available") || strings.Contains(m, "wrong passphrase") {
			return fmt.Errorf("%w (%s)", ErrWrongPassword, ue.Message)
		}
	}
	return err
}

// teardown locks and detaches what attach set up, ignoring errors: it runs
// after another failure.
func teardown(b Backend, loop, cleartext dbus.ObjectPath) {
	if cleartext != "" {
		_ = b.Lock(loop)
	}
	if loop != "" {
		_ = b.LoopDelete(loop)
	}
}

// Close locks an unlocked (NoMount) volume and detaches its loop device.
func Close(b Backend, res Result) error {
	if res.Cleartext != "" {
		if err := b.Lock(res.Loop); err != nil {
			return err
		}
	}
	return deleteLoop(b, res.Loop)
}

// deleteLoop detaches a loop device. If it is gone already (detached by hand,
// or by another program), that is not an error.
func deleteLoop(b Backend, loop dbus.ObjectPath) error {
	err := b.LoopDelete(loop)
	if err == nil {
		return nil
	}
	vols, lerr := b.Volumes()
	if lerr == nil {
		for _, v := range vols {
			if v.Loop == loop {
				return err
			}
		}
		return nil // gone already
	}
	return err
}

// resolveFormat checks whether the volume uses the current password format.
// If only the legacy format opens it, a writable volume is rewritten to the
// current format before mounting. The salt is unchanged, so the YubiKey
// response is reused.
func resolveFormat(opts Options, salt, current []byte) (password []byte, updated, legacy bool, err error) {
	currentFn := constantPassword(current)
	vol, openErr := vc.Open(opts.Path, opts.PIM, true, currentFn)
	if openErr == nil {
		vol.Close()
		return current, false, false, nil
	}
	if !errors.Is(openErr, vc.ErrBadHeader) {
		return current, false, false, nil
	}

	legacyPassword, err := opts.LegacyPasswordFunc(salt)
	if err != nil {
		return current, false, false, fmt.Errorf("linuxmount: derive legacy password: %w", err)
	}
	legacyFn := constantPassword(legacyPassword)
	vol, err = vc.Open(opts.Path, opts.PIM, true, legacyFn)
	if err != nil {
		clear(legacyPassword)
		return current, false, false, nil
	}
	vol.Close()

	if opts.ReadOnly {
		clear(current)
		return legacyPassword, false, true, nil
	}
	if err := vc.ReencryptHeaders(opts.Path, opts.PIM, legacyFn, currentFn); err != nil {
		clear(current)
		return legacyPassword, false, true, nil
	}
	clear(legacyPassword)
	return current, true, false, nil
}

func constantPassword(password []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) {
		return append([]byte(nil), password...), nil
	}
}

// List returns the unlocked volumes that the current user set up.
func List(b Backend) ([]udisks.Volume, error) {
	vols, err := b.Volumes()
	if err != nil {
		return nil, err
	}
	uid := uint32(os.Getuid())
	var out []udisks.Volume
	for _, v := range vols {
		if v.Cleartext != "" && v.SetupByUID == uid {
			out = append(out, v)
		}
	}
	return out, nil
}

// Find resolves a volume file, mount point, loop device or cleartext device
// to an unlocked volume of the current user.
func Find(b Backend, target string) (udisks.Volume, error) {
	vols, err := List(b)
	if err != nil {
		return udisks.Volume{}, err
	}
	abs, _ := filepath.Abs(target)
	clean := filepath.Clean(target)
	for _, v := range vols {
		if v.BackingFile == abs || v.LoopDevice == clean || v.CleartextDevice == clean {
			return v, nil
		}
		for _, mp := range v.MountPoints {
			if mp == clean || mp == abs {
				return v, nil
			}
		}
	}
	return udisks.Volume{}, fmt.Errorf("no ykVera volume matches %s", target)
}

// ErrFilesOpen is returned by Unmount when files on the volume stay open.
var ErrFilesOpen = errors.New("files on the volume are open")

// Unmount unmounts the filesystem, locks the volume and detaches the loop
// device. Without force, a busy filesystem is retried briefly before
// ErrFilesOpen is returned; nothing is torn down then.
func Unmount(b Backend, v udisks.Volume, force bool) error {
	if len(v.MountPoints) > 0 {
		err := b.Unmount(v.Cleartext, force)
		for i := 0; i < unmountRetries && !force && errors.Is(err, udisks.ErrDeviceBusy); i++ {
			time.Sleep(unmountDelay)
			err = b.Unmount(v.Cleartext, false)
		}
		switch {
		case errors.Is(err, udisks.ErrDeviceBusy):
			return fmt.Errorf("%w: %v", ErrFilesOpen, err)
		case err != nil && !errors.Is(err, udisks.ErrNotMounted):
			return err
		}
	}
	// Watch may lock it first, once it sees the filesystem unmounted.
	if err := lock(b, v); err != nil {
		return err
	}
	return deleteLoop(b, v.Loop)
}

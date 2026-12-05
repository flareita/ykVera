package winmount

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"ykvera/internal/vc"
	"ykvera/internal/winioctl"
)

// Driver is implemented by *winioctl.Driver and by test fakes.
type Driver interface {
	Mount(winioctl.MountOptions) (winioctl.MountResult, error)
	Unmount(driveNo int, force bool) error
	List() ([]winioctl.Volume, error)
}

// PasswordFunc derives the VeraCrypt password from the volume salt.
type PasswordFunc func(salt []byte) ([]byte, error)

// Options are the inputs for Mount. DriveNo -1 picks the first free letter.
type Options struct {
	Path               string
	Password           []byte
	PasswordFunc       PasswordFunc
	LegacyPasswordFunc PasswordFunc
	PIM                int
	DriveNo            int
	ReadOnly           bool
	Label              string
	UseBackupHeader    bool
	Driver             Driver
}

// Result describes a successful mount.
type Result struct {
	DriveNo     int
	DriveLetter string
	Mount       winioctl.MountResult
	Updated     bool
	Legacy      bool
}

// Mount reads the salt, derives the password with PasswordFunc, selects a drive
// and mounts the volume through the driver.
func Mount(opts Options) (Result, error) {
	if opts.Path == "" {
		return Result{}, errors.New("winmount: empty volume path")
	}
	if opts.Driver == nil {
		return Result{}, errors.New("winmount: nil driver")
	}

	var password []byte
	updated := false
	legacy := false
	switch {
	case len(opts.Password) > 0:
		if err := refuseTrueCrypt(opts); err != nil {
			return Result{}, err
		}
		password = append([]byte(nil), opts.Password...)
	case opts.PasswordFunc != nil:
		salt, err := ReadSalt(opts.Path)
		if err != nil {
			return Result{}, err
		}
		password, err = opts.PasswordFunc(salt)
		if err != nil {
			return Result{}, fmt.Errorf("winmount: derive password: %w", err)
		}
		if opts.LegacyPasswordFunc != nil {
			password, updated, legacy, err = resolveFormat(opts, salt, password)
			if err != nil {
				clear(password)
				return Result{}, err
			}
		}
	default:
		return Result{}, errors.New("winmount: no password or password function")
	}
	defer clear(password)

	driveNo := opts.DriveNo
	if driveNo < 0 {
		var err error
		driveNo, err = nextFreeDrive(opts.Driver)
		if err != nil {
			return Result{}, err
		}
	}

	result, err := opts.Driver.Mount(winioctl.MountOptions{
		Path:            opts.Path,
		Password:        password,
		PIM:             opts.PIM,
		DriveNo:         driveNo,
		ReadOnly:        opts.ReadOnly,
		Label:           opts.Label,
		UseBackupHeader: opts.UseBackupHeader,
	})
	if err != nil {
		return Result{}, err
	}

	letter := string(rune('A'+driveNo)) + ":"
	notifyDriveAdded(letter)
	return Result{
		DriveNo:     driveNo,
		DriveLetter: letter,
		Mount:       result,
		Updated:     updated,
		Legacy:      legacy,
	}, nil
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
		return current, false, false, fmt.Errorf("winmount: derive legacy password: %w", err)
	}
	legacyFn := constantPassword(legacyPassword)
	vol, err = vc.Open(opts.Path, opts.PIM, true, legacyFn)
	if err != nil {
		clear(legacyPassword)
		return current, false, false, nil
	}
	vol.Close()

	if opts.ReadOnly {
		return legacyPassword, false, true, nil
	}
	if err := vc.ReencryptHeaders(opts.Path, opts.PIM, legacyFn, currentFn); err != nil {
		return legacyPassword, false, true, nil
	}
	clear(legacyPassword)
	return current, true, false, nil
}

// ErrTrueCrypt is returned when a typed password opens a TrueCrypt volume.
// VeraCrypt 1.26 dropped TrueCrypt mode, so the bundled driver cannot mount
// it; ykvera can convert the headers to VeraCrypt first.
var ErrTrueCrypt = errors.New("this is a TrueCrypt volume, which the VeraCrypt driver no longer mounts: convert it to VeraCrypt with Change password (CLI: ykvera-win change-password -no-yubikey), after copying the file")

// refuseTrueCrypt opens the header in Go before the driver sees the password.
// Any other outcome, including a wrong password, is left to the driver.
func refuseTrueCrypt(opts Options) error {
	vol, err := vc.Open(opts.Path, opts.PIM, true, constantPassword(opts.Password))
	if err != nil {
		return nil
	}
	trueCrypt := vol.TrueCrypt()
	vol.Close()
	if trueCrypt {
		return ErrTrueCrypt
	}
	return nil
}

func constantPassword(password []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) {
		return append([]byte(nil), password...), nil
	}
}

// Unmount retry policy, as in VeraCrypt's UnmountVolume: Explorer, the search
// indexer and antivirus often hold a handle for a moment after the user closes
// the last window, so the first attempt can fail with "files open".
var (
	unmountRetries    = 30
	unmountRetryDelay = 50 * time.Millisecond
	// Time for Explorer to close the windows asked to close before dismounting.
	explorerCloseDelay = 250 * time.Millisecond
)

// Unmount dismounts the volume at driveNo. Before asking the driver it closes
// the Explorer windows showing the drive and tells Explorer the drive is
// gone, as VeraCrypt does, so Explorer releases its handles. Without force, a "files open" answer is retried briefly
// before ErrFilesOpen is returned.
func Unmount(driver Driver, driveNo int, force bool) error {
	if driver == nil {
		return errors.New("winmount: nil driver")
	}
	letter := string(rune('A'+driveNo)) + ":"
	if closeExplorerWindows(driveNo) > 0 {
		time.Sleep(explorerCloseDelay)
	}
	// As VeraCrypt's BroadcastDeviceChange: Explorer keeps directory handles
	// on every drive shown in the navigation pane and ignores
	// DBT_DEVICEREMOVEPENDING; only "drive removed" makes it let go. If the
	// dismount fails, the drive is announced again.
	notifyDriveRemovedSync(letter)
	notifyDriveRemovePending(driveNo)

	err := driver.Unmount(driveNo, force)
	for i := 0; i < unmountRetries && !force && errors.Is(err, winioctl.ErrFilesOpen); i++ {
		time.Sleep(unmountRetryDelay)
		err = driver.Unmount(driveNo, false)
	}
	if err != nil {
		notifyDriveAdded(letter)
		return err
	}
	notifyDriveRemoveComplete(driveNo)
	notifyDriveRemovedSync(letter)
	return nil
}

// List returns the volumes mounted by the driver.
func List(driver Driver) ([]winioctl.Volume, error) {
	if driver == nil {
		return nil, errors.New("winmount: nil driver")
	}
	return driver.List()
}

// ReadSalt returns the 64-byte plaintext salt at the start of the volume.
func ReadSalt(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("winmount: open volume: %w", err)
	}
	defer f.Close()

	raw := make([]byte, vc.SaltSize)
	if _, err := io.ReadFull(f, raw); err != nil {
		return nil, fmt.Errorf("winmount: read salt: %w", err)
	}
	return vc.Salt(raw), nil
}

func nextFreeDrive(driver Driver) (int, error) {
	volumes, err := driver.List()
	if err != nil {
		return 0, fmt.Errorf("winmount: list mounted volumes: %w", err)
	}

	var used [26]bool
	mask := platformUsedDrives()
	for i := range used {
		if mask&(1<<uint(i)) != 0 {
			used[i] = true
		}
	}
	for _, volume := range volumes {
		if volume.DriveNo >= 0 && volume.DriveNo < len(used) {
			used[volume.DriveNo] = true
		}
	}
	for i := 2; i < len(used); i++ {
		if !used[i] {
			return i, nil
		}
	}
	return 0, errors.New("winmount: no free drive letter")
}

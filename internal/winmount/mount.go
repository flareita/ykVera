package winmount

import (
	"errors"
	"fmt"
	"io"
	"os"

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
	Path            string
	Password        []byte
	PasswordFunc    PasswordFunc
	PIM             int
	DriveNo         int
	ReadOnly        bool
	Label           string
	UseBackupHeader bool
	Driver          Driver
}

// Result describes a successful mount.
type Result struct {
	DriveNo     int
	DriveLetter string
	Mount       winioctl.MountResult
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
	switch {
	case len(opts.Password) > 0:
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

	return Result{
		DriveNo:     driveNo,
		DriveLetter: string(rune('A'+driveNo)) + ":",
		Mount:       result,
	}, nil
}

// Unmount dismounts the volume at driveNo.
func Unmount(driver Driver, driveNo int, force bool) error {
	if driver == nil {
		return errors.New("winmount: nil driver")
	}
	return driver.Unmount(driveNo, force)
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
	for _, volume := range volumes {
		if volume.DriveNo >= 0 && volume.DriveNo < len(used) {
			used[volume.DriveNo] = true
		}
	}
	for i := range used {
		if !used[i] {
			return i, nil
		}
	}
	return 0, errors.New("winmount: no free drive letter")
}

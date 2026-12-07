// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package winioctl

import (
	"encoding/binary"
	"fmt"

	"golang.org/x/sys/windows"
)

// Driver is an open handle to the VeraCrypt control device.
type Driver struct {
	h windows.Handle
}

// Open opens the VeraCrypt control device.
func Open() (*Driver, error) {
	path, err := windows.UTF16PtrFromString(devicePath)
	if err != nil {
		return nil, fmt.Errorf("winioctl: encode device path: %w", err)
	}
	h, err := windows.CreateFile(path, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("winioctl: open %s: %w", devicePath, err)
	}
	return &Driver{h: h}, nil
}

// Close closes the control device.
func (d *Driver) Close() error {
	if d == nil || d.h == 0 {
		return nil
	}
	err := windows.CloseHandle(d.h)
	d.h = 0
	return err
}

// Version returns the driver's VERSION_NUM.
func (d *Driver) Version() (uint32, error) {
	var out [4]byte
	if _, err := d.call(ioctlGetDriverVersion, nil, out[:]); err != nil {
		return 0, fmt.Errorf("winioctl: get driver version: %w", err)
	}
	return binary.LittleEndian.Uint32(out[:]), nil
}

// CheckVersion fails unless the loaded driver matches the pinned interface.
func (d *Driver) CheckVersion() error {
	version, err := d.Version()
	if err != nil {
		return err
	}
	if version != SupportedDriverVersion {
		return fmt.Errorf("%w: got 0x%04x, want 0x%04x",
			ErrDriverVersion, version, SupportedDriverVersion)
	}
	return nil
}

// Mount unlocks and mounts a file-hosted volume through the VeraCrypt driver.
func (d *Driver) Mount(opt MountOptions) (MountResult, error) {
	buf, err := buildMountBuffer(opt)
	if err != nil {
		return MountResult{}, err
	}
	defer clear(buf)

	if _, err := d.call(ioctlMountVolume, buf, buf); err != nil {
		return MountResult{}, fmt.Errorf("winioctl: mount: %w", err)
	}

	result := parseMountResult(buf)
	result.DriveNo = opt.DriveNo
	if err := codeError(result.ReturnCode); err != nil {
		return result, err
	}
	return result, nil
}

// Unmount dismounts the volume mounted at driveNo.
func (d *Driver) Unmount(driveNo int, force bool) error {
	if driveNo < 0 || driveNo > 25 {
		return fmt.Errorf("winioctl: drive number %d out of range", driveNo)
	}

	buf := make([]byte, unmountStructSize)
	defer clear(buf)
	putUint32(buf, unmDriveNo, uint32(driveNo))
	putUint32(buf, unmIgnoreOpen, boolUint32(force))

	if _, err := d.call(ioctlUnmountVolume, buf, buf); err != nil {
		return fmt.Errorf("winioctl: unmount: %w", err)
	}

	code := int32(getUint32(buf, unmReturnCode))
	if code == 5 {
		return ErrNotMounted
	}
	if err := codeError(code); err != nil {
		return err
	}
	return nil
}

// MountedMask returns the driver's ulMountedDrives bitfield without parsing
// the full MOUNT_LIST_STRUCT.
func (d *Driver) MountedMask() (uint32, error) {
	buf := make([]byte, mountListStructSize)
	defer clear(buf)
	if _, err := d.call(ioctlGetMountedVolumes, nil, buf); err != nil {
		return 0, fmt.Errorf("winioctl: get mounted volumes: %w", err)
	}
	return getUint32(buf, mlMountedDrives), nil
}

// List returns the volumes currently mounted by the driver.
func (d *Driver) List() ([]Volume, error) {
	buf := make([]byte, mountListStructSize)
	defer clear(buf)
	if _, err := d.call(ioctlGetMountedVolumes, nil, buf); err != nil {
		return nil, fmt.Errorf("winioctl: list mounted volumes: %w", err)
	}
	return parseMountList(buf), nil
}

func (d *Driver) call(code uint32, in, out []byte) (uint32, error) {
	var returned uint32
	var inPtr, outPtr *byte
	if len(in) > 0 {
		inPtr = &in[0]
	}
	if len(out) > 0 {
		outPtr = &out[0]
	}
	err := windows.DeviceIoControl(d.h, code, inPtr, uint32(len(in)),
		outPtr, uint32(len(out)), &returned, nil)
	return returned, err
}

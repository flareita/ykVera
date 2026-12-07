// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winioctl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

const (
	devicePath = `\\.\VeraCrypt`

	// VeraCrypt 1.26.31 declares VERSION_NUM as 0x0126.
	SupportedDriverVersion = 0x0126
	sha512PRF              = 1

	tcMaxPath   = 260
	maxPassword = 128

	mountStructSize     = 982
	mountListStructSize = 17424
	unmountStructSize   = 16
	volumeIDSize        = 32
)

const (
	mntReturnCode             = 0
	mntDirty                  = 4
	mntReadOnlyAccessDenied   = 8
	mntReadOnlyWriteProtected = 12
	mntVolume                 = 16
	mntPassword               = 536
	mntCache                  = 672
	mntDriveNo                = 676
	mntBytesPerSector         = 680
	mntReadOnly               = 684
	mntRemovable              = 688
	mntExclusiveAccess        = 692
	mntMountManager           = 696
	mntPreserveTimestamp      = 700
	mntPartitionSysEnc        = 704
	mntPartitionSysEncDrive   = 708
	mntSystemFavorite         = 712
	mntProtectHidden          = 716
	mntProtectedPassword      = 720
	mntUseBackupHeader        = 856
	mntRecoveryMode           = 860
	mntPkcs5                  = 864
	mntProtectedPkcs5         = 868
	mntReadOnlyPartial        = 872
	mntBytesPerPhysical       = 876
	mntPim                    = 880
	mntProtectedPim           = 884
	mntLabel                  = 888
	mntIsNTFS                 = 954
	mntDriverSetLabel         = 958
	mntCachePim               = 962
	mntMaxTransfer            = 966
	mntMaxPages               = 970
	mntAlignment              = 974
	mntMasterKeyVulnerable    = 978
)

const (
	unmDriveNo    = 0
	unmIgnoreOpen = 4
	unmHiddenProt = 8
	unmReturnCode = 12
)

const (
	mlMountedDrives = 0
	mlVolume        = 4
	mlLabel         = mlVolume + 26*tcMaxPath*2
	mlVolumeID      = mlLabel + 26*33*2
	mlDiskLength    = mlVolumeID + 26*volumeIDSize*2
	mlEA            = mlDiskLength + 26*8
	mlVolumeType    = mlEA + 26*4
	mlReserved      = mlVolumeType + 26*4
)

// CTL_CODE(FILE_DEVICE_UNKNOWN, 0x800+code, METHOD_BUFFERED, FILE_ANY_ACCESS).
const (
	ioctlGetDriverVersion    = (0x22 << 16) | ((0x800 + 1) << 2)
	ioctlMountVolume         = (0x22 << 16) | ((0x800 + 3) << 2)
	ioctlUnmountVolume       = (0x22 << 16) | ((0x800 + 4) << 2)
	ioctlGetMountedVolumes   = (0x22 << 16) | ((0x800 + 6) << 2)
	ioctlGetVolumeProperties = (0x22 << 16) | ((0x800 + 7) << 2)
	ioctlIsAnyVolumeMounted  = (0x22 << 16) | ((0x800 + 10) << 2)
)

var (
	ErrWrongPassword  = errors.New("veracrypt driver: wrong password")
	ErrBadVolume      = errors.New("veracrypt driver: bad volume format")
	ErrDriveNotFound  = errors.New("veracrypt driver: drive not found")
	ErrFilesOpen      = errors.New("veracrypt driver: files are open")
	ErrDriverVersion  = errors.New("veracrypt driver: unsupported driver version")
	ErrAlreadyMounted = errors.New("veracrypt driver: volume already mounted")
	ErrNoFreeDrive    = errors.New("veracrypt driver: no free drive letter")
	ErrFileOpenFailed = errors.New("veracrypt driver: cannot open volume")
	ErrAccessDenied   = errors.New("veracrypt driver: access denied")
	ErrNotMounted     = errors.New("veracrypt driver: volume is not mounted")
)

// MountOptions are the fields ykVera sets before TC_IOCTL_MOUNT_VOLUME.
type MountOptions struct {
	Path            string
	Password        []byte
	PIM             int
	DriveNo         int
	ReadOnly        bool
	Label           string
	UseBackupHeader bool
}

// MountResult mirrors the output fields ykVera uses from MOUNT_STRUCT.
type MountResult struct {
	DriveNo                           int
	ReturnCode                        int32
	FilesystemDirty                   bool
	ReadOnlyAfterAccessDenied         bool
	ReadOnlyAfterDeviceWriteProtected bool
}

// Volume is one entry returned by TC_IOCTL_GET_MOUNTED_VOLUMES.
type Volume struct {
	DriveNo     int
	DriveLetter string
	Volume      string
	Label       string
	VolumeID    [volumeIDSize]byte
	DiskLength  uint64
	EA          int32
	VolumeType  int32
}

func buildMountBuffer(opt MountOptions) ([]byte, error) {
	if opt.Path == "" {
		return nil, errors.New("winioctl: empty volume path")
	}
	if opt.DriveNo < 0 || opt.DriveNo > 25 {
		return nil, fmt.Errorf("winioctl: drive number %d out of range", opt.DriveNo)
	}
	if len(opt.Password) > maxPassword {
		return nil, fmt.Errorf("winioctl: password is %d bytes, max %d", len(opt.Password), maxPassword)
	}
	if opt.PIM < 0 {
		return nil, fmt.Errorf("winioctl: negative PIM %d", opt.PIM)
	}
	if utf16Len(opt.Path) >= tcMaxPath {
		return nil, fmt.Errorf("winioctl: volume path is too long for TC_MAX_PATH")
	}

	buf := make([]byte, mountStructSize)
	putUTF16(buf, mntVolume, tcMaxPath, opt.Path)
	putUint32(buf, mntPassword, uint32(len(opt.Password)))
	copy(buf[mntPassword+4:], opt.Password)

	putUint32(buf, mntCache, 0)
	putUint32(buf, mntDriveNo, uint32(opt.DriveNo))
	putUint32(buf, mntBytesPerSector, 512)
	putUint32(buf, mntReadOnly, boolUint32(opt.ReadOnly))
	putUint32(buf, mntRemovable, 0)
	putUint32(buf, mntExclusiveAccess, 1)
	putUint32(buf, mntMountManager, 1)
	putUint32(buf, mntPreserveTimestamp, 0)
	putUint32(buf, mntPartitionSysEnc, 0)
	putUint32(buf, mntSystemFavorite, 0)
	putUint32(buf, mntProtectHidden, 0)
	putUint32(buf, mntUseBackupHeader, boolUint32(opt.UseBackupHeader))
	putUint32(buf, mntRecoveryMode, 0)
	putUint32(buf, mntPkcs5, sha512PRF)
	putUint32(buf, mntBytesPerPhysical, 512)
	putUint32(buf, mntPim, uint32(opt.PIM))
	putUTF16(buf, mntLabel, 33, opt.Label)
	putUint32(buf, mntMaxTransfer, 65536)
	putUint32(buf, mntMaxPages, 17)
	putUint32(buf, mntAlignment, 0)
	putUint32(buf, mntCachePim, 0)

	return buf, nil
}

func parseMountResult(buf []byte) MountResult {
	return MountResult{
		ReturnCode:                        int32(getUint32(buf, mntReturnCode)),
		FilesystemDirty:                   getUint32(buf, mntDirty) != 0,
		ReadOnlyAfterAccessDenied:         getUint32(buf, mntReadOnlyAccessDenied) != 0,
		ReadOnlyAfterDeviceWriteProtected: getUint32(buf, mntReadOnlyWriteProtected) != 0,
	}
}

func parseMountList(buf []byte) []Volume {
	mounted := getUint32(buf, mlMountedDrives)
	volumes := make([]Volume, 0, 26)
	for i := 0; i < 26; i++ {
		if mounted&(1<<uint(i)) == 0 {
			continue
		}
		var id [volumeIDSize]byte
		copy(id[:], buf[mlVolumeID+i*volumeIDSize*2:])

		volumes = append(volumes, Volume{
			DriveNo:     i,
			DriveLetter: string(rune('A'+i)) + ":",
			Volume:      normalizeVolumePath(getUTF16(buf, mlVolume+i*tcMaxPath*2, tcMaxPath)),
			Label:       getUTF16(buf, mlLabel+i*33*2, 33),
			VolumeID:    id,
			DiskLength:  binary.LittleEndian.Uint64(buf[mlDiskLength+i*8:]),
			EA:          int32(getUint32(buf, mlEA+i*4)),
			VolumeType:  int32(getUint32(buf, mlVolumeType+i*4)),
		})
	}
	return volumes
}

func normalizeVolumePath(path string) string {
	path = strings.TrimPrefix(path, `\??\`)
	if strings.HasPrefix(path, `UNC\`) {
		path = `\\` + strings.TrimPrefix(path, `UNC\`)
	}
	return path
}

func codeError(code int32) error {
	switch code {
	case 0:
		return nil
	case 3:
		return ErrWrongPassword
	case 4:
		return ErrBadVolume
	case 5:
		return ErrDriveNotFound
	case 6:
		return ErrFilesOpen
	case 15:
		return ErrDriverVersion
	case 21:
		return ErrAlreadyMounted
	case 22:
		return ErrNoFreeDrive
	case 23:
		return ErrFileOpenFailed
	case 26:
		return ErrAccessDenied
	default:
		return fmt.Errorf("veracrypt driver error %d", code)
	}
}

func putUint32(buf []byte, off int, v uint32) {
	binary.LittleEndian.PutUint32(buf[off:], v)
}

func getUint32(buf []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(buf[off:])
}

func putUTF16(buf []byte, off, maxUnits int, s string) {
	units := utf16.Encode([]rune(s))
	if len(units) > maxUnits-1 {
		units = units[:maxUnits-1]
	}
	for i, unit := range units {
		binary.LittleEndian.PutUint16(buf[off+i*2:], unit)
	}
}

func getUTF16(buf []byte, off, maxUnits int) string {
	units := make([]uint16, 0, maxUnits)
	for i := 0; i < maxUnits; i++ {
		unit := binary.LittleEndian.Uint16(buf[off+i*2:])
		if unit == 0 {
			break
		}
		units = append(units, unit)
	}
	return string(utf16.Decode(units))
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func boolUint32(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winioctl

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestIoctlCodes(t *testing.T) {
	cases := map[uint32]uint32{
		ioctlGetDriverVersion:    0x222004,
		ioctlMountVolume:         0x22200c,
		ioctlUnmountVolume:       0x222010,
		ioctlGetMountedVolumes:   0x222018,
		ioctlGetVolumeProperties: 0x22201c,
		ioctlIsAnyVolumeMounted:  0x222028,
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("ioctl code 0x%x, want 0x%x", got, want)
		}
	}
}

func TestMountLayout(t *testing.T) {
	offsets := map[string]struct {
		got  int
		want int
	}{
		"return code":               {mntReturnCode, 0},
		"dirty":                     {mntDirty, 4},
		"read-only access denied":   {mntReadOnlyAccessDenied, 8},
		"read-only write protected": {mntReadOnlyWriteProtected, 12},
		"volume":                    {mntVolume, 16},
		"password":                  {mntPassword, 536},
		"cache":                     {mntCache, 672},
		"drive number":              {mntDriveNo, 676},
		"bytes per sector":          {mntBytesPerSector, 680},
		"read-only":                 {mntReadOnly, 684},
		"removable":                 {mntRemovable, 688},
		"exclusive":                 {mntExclusiveAccess, 692},
		"mount manager":             {mntMountManager, 696},
		"preserve timestamp":        {mntPreserveTimestamp, 700},
		"partition sysenc":          {mntPartitionSysEnc, 704},
		"partition sysenc drive":    {mntPartitionSysEncDrive, 708},
		"system favorite":           {mntSystemFavorite, 712},
		"protect hidden":            {mntProtectHidden, 716},
		"protected password":        {mntProtectedPassword, 720},
		"use backup header":         {mntUseBackupHeader, 856},
		"recovery mode":             {mntRecoveryMode, 860},
		"pkcs5":                     {mntPkcs5, 864},
		"protected pkcs5":           {mntProtectedPkcs5, 868},
		"read-only partial sysenc":  {mntReadOnlyPartial, 872},
		"bytes per physical sector": {mntBytesPerPhysical, 876},
		"pim":                       {mntPim, 880},
		"protected pim":             {mntProtectedPim, 884},
		"label":                     {mntLabel, 888},
		"is ntfs":                   {mntIsNTFS, 954},
		"driver set label":          {mntDriverSetLabel, 958},
		"cache pim":                 {mntCachePim, 962},
		"max transfer":              {mntMaxTransfer, 966},
		"max pages":                 {mntMaxPages, 970},
		"alignment":                 {mntAlignment, 974},
		"master key vulnerable":     {mntMasterKeyVulnerable, 978},
	}
	for name, off := range offsets {
		if off.got != off.want {
			t.Errorf("%s offset %d, want %d", name, off.got, off.want)
		}
	}
	if mountStructSize != 982 {
		t.Fatalf("mount struct size %d, want 982", mountStructSize)
	}
	if mountListStructSize != 17424 {
		t.Fatalf("mount list size %d, want 17424", mountListStructSize)
	}
}

func TestBuildMountBuffer(t *testing.T) {
	password := []byte("correct horse battery staple")
	buf, err := buildMountBuffer(MountOptions{
		Path:            `C:\vault.hc`,
		Password:        password,
		PIM:             42,
		DriveNo:         5,
		ReadOnly:        true,
		Label:           "Vault",
		UseBackupHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(buf) != mountStructSize {
		t.Fatalf("buffer is %d bytes, want %d", len(buf), mountStructSize)
	}

	checks := []struct {
		name string
		off  int
		want uint32
	}{
		{"password length", mntPassword, uint32(len(password))},
		{"cache", mntCache, 0},
		{"drive", mntDriveNo, 5},
		{"sector", mntBytesPerSector, 512},
		{"read-only", mntReadOnly, 1},
		{"removable", mntRemovable, 0},
		{"exclusive", mntExclusiveAccess, 1},
		{"mount manager", mntMountManager, 1},
		{"preserve timestamp", mntPreserveTimestamp, 0},
		{"sysenc", mntPartitionSysEnc, 0},
		{"system favorite", mntSystemFavorite, 0},
		{"protect hidden", mntProtectHidden, 0},
		{"backup header", mntUseBackupHeader, 1},
		{"recovery", mntRecoveryMode, 0},
		{"pkcs5", mntPkcs5, sha512PRF},
		{"physical sector", mntBytesPerPhysical, 512},
		{"pim", mntPim, 42},
		{"max transfer", mntMaxTransfer, 65536},
		{"max pages", mntMaxPages, 17},
		{"alignment", mntAlignment, 0},
		{"cache pim", mntCachePim, 0},
	}
	for _, c := range checks {
		if got := getUint32(buf, c.off); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}

	if got := getUTF16(buf, mntVolume, tcMaxPath); got != `C:\vault.hc` {
		t.Errorf("volume = %q", got)
	}
	if got := getUTF16(buf, mntLabel, 33); got != "Vault" {
		t.Errorf("label = %q", got)
	}
	start := mntPassword + 4
	if !bytes.Equal(buf[start:start+len(password)], password) {
		t.Error("password bytes were not copied")
	}
	if buf[start+len(password)] != 0 {
		t.Error("password is not null-terminated")
	}
}

func TestBuildMountBufferRejects(t *testing.T) {
	longPath := string(bytes.Repeat([]byte{'a'}, tcMaxPath))
	cases := []struct {
		name string
		opt  MountOptions
	}{
		{"empty path", MountOptions{DriveNo: 0}},
		{"negative drive", MountOptions{Path: `C:\v.hc`, DriveNo: -1}},
		{"drive too big", MountOptions{Path: `C:\v.hc`, DriveNo: 26}},
		{"negative pim", MountOptions{Path: `C:\v.hc`, DriveNo: 0, PIM: -1}},
		{"long password", MountOptions{Path: `C:\v.hc`, DriveNo: 0, Password: bytes.Repeat([]byte{'x'}, maxPassword+1)}},
		{"long path", MountOptions{Path: longPath, DriveNo: 0}},
	}
	for _, c := range cases {
		if _, err := buildMountBuffer(c.opt); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}

func TestParseMountList(t *testing.T) {
	buf := make([]byte, mountListStructSize)
	binary.LittleEndian.PutUint32(buf[mlMountedDrives:], (1<<0)|(1<<2))
	putUTF16(buf, mlVolume+0*tcMaxPath*2, tcMaxPath, `C:\one.hc`)
	putUTF16(buf, mlLabel+0*33*2, 33, "One")
	putUTF16(buf, mlVolume+2*tcMaxPath*2, tcMaxPath, `C:\two.hc`)
	putUTF16(buf, mlLabel+2*33*2, 33, "Two")
	binary.LittleEndian.PutUint64(buf[mlDiskLength+0*8:], 1024)
	binary.LittleEndian.PutUint64(buf[mlDiskLength+2*8:], 2048)
	binary.LittleEndian.PutUint32(buf[mlEA+2*4:], 7)
	binary.LittleEndian.PutUint32(buf[mlVolumeType+2*4:], 1)

	vols := parseMountList(buf)
	if len(vols) != 2 {
		t.Fatalf("got %d volumes, want 2", len(vols))
	}
	if vols[0].DriveLetter != "A:" || vols[0].Volume != `C:\one.hc` || vols[0].Label != "One" || vols[0].DiskLength != 1024 {
		t.Errorf("first volume = %+v", vols[0])
	}
	if vols[1].DriveLetter != "C:" || vols[1].Volume != `C:\two.hc` || vols[1].Label != "Two" || vols[1].DiskLength != 2048 || vols[1].EA != 7 || vols[1].VolumeType != 1 {
		t.Errorf("second volume = %+v", vols[1])
	}
}

func TestNormalizeVolumePath(t *testing.T) {
	cases := map[string]string{
		`\??\C:\vault.hc`:         `C:\vault.hc`,
		`\??\UNC\server\vault.hc`: `\\server\vault.hc`,
		`C:\vault.hc`:             `C:\vault.hc`,
	}
	for got, want := range cases {
		if normalized := normalizeVolumePath(got); normalized != want {
			t.Errorf("%q: got %q, want %q", got, normalized, want)
		}
	}
}

func TestCodeError(t *testing.T) {
	cases := []struct {
		code int32
		want error
	}{
		{0, nil},
		{3, ErrWrongPassword},
		{4, ErrBadVolume},
		{5, ErrDriveNotFound},
		{6, ErrFilesOpen},
		{15, ErrDriverVersion},
		{21, ErrAlreadyMounted},
		{22, ErrNoFreeDrive},
		{23, ErrFileOpenFailed},
		{26, ErrAccessDenied},
	}
	for _, c := range cases {
		err := codeError(c.code)
		if c.want == nil {
			if err != nil {
				t.Errorf("code %d: %v", c.code, err)
			}
			continue
		}
		if !errors.Is(err, c.want) {
			t.Errorf("code %d: %v, want %v", c.code, err, c.want)
		}
	}
}

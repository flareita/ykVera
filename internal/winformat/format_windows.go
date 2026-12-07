// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package winformat

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Volume formats driveLetter as exFAT or NTFS using Windows format.com.
func Volume(driveLetter, fs, label string) error {
	drive := strings.TrimSuffix(strings.TrimSpace(driveLetter), ":")
	if len(drive) != 1 {
		return fmt.Errorf("winformat: invalid drive letter %q", driveLetter)
	}
	drive = strings.ToUpper(drive) + ":"

	fs = strings.ToLower(strings.TrimSpace(fs))
	if fs != "exfat" && fs != "ntfs" {
		return fmt.Errorf("winformat: unsupported filesystem %q", fs)
	}

	formatExe := filepath.Join(os.Getenv("SystemRoot"), "System32", "format.com")
	if _, err := os.Stat(formatExe); err != nil {
		formatExe = "format.com"
	}

	args := []string{drive, "/FS:" + strings.ToUpper(fs), "/Q", "/Y"}
	if label != "" {
		args = append(args, "/V:"+label)
	}

	cmd := exec.Command(formatExe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("format.com: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

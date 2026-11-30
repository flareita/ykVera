//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func formatVolume(driveLetter, fs, label string) error {
	formatExe := filepath.Join(os.Getenv("SystemRoot"), "System32", "format.com")
	if _, err := os.Stat(formatExe); err != nil {
		formatExe = "format.com"
	}

	args := []string{driveLetter, "/FS:" + strings.ToUpper(fs), "/Q", "/Y"}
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

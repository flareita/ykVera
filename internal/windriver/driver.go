// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package windriver

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	ServiceName    = "veracrypt"
	DriverFileName = "veracrypt.sys"

	x64SHA256   = "7745b5194e5b4659cf3f8dd57096a18ee4c810899dad69081168d43e3683501e"
	arm64SHA256 = "59b41024e549ebeb49d5caf22bb8986e43d1d2bad472ba8ac39b3f91985a418a"
)

// ErrUnsupported is returned by the non-Windows stubs.
var ErrUnsupported = errors.New("windriver: Windows only")

// Options configure EnsureLoaded. Empty fields use defaults.
type Options struct {
	SourcePath     string
	ExpectedSHA256 string
	ServiceName    string
	DriverPath     string
}

// Status reports the installed driver service.
type Status struct {
	ServiceName   string
	ServiceExists bool
	Running       bool
	Version       uint32
	DriverPath    string
}

// DefaultDriverPath is the path VeraCrypt uses for the installed driver.
func DefaultDriverPath() (string, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		return "", errors.New("windriver: SystemRoot is not set")
	}
	return filepath.Join(root, "System32", "drivers", DriverFileName), nil
}

// DefaultSourcePath looks for the vendored driver next to the executable and
// in the common build-tree locations.
func DefaultSourcePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("windriver: find executable: %w", err)
	}
	arch, err := archDirFor(runtime.GOARCH)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "driver", DriverFileName),
		filepath.Join(dir, DriverFileName),
	}
	for _, up := range []string{"..", "../..", "../../.."} {
		candidates = append(candidates,
			filepath.Join(dir, up, "third_party", "veracrypt-driver", arch, DriverFileName))
	}
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("windriver: %s not found near %s, run scripts/vendor-veracrypt-driver.py", DriverFileName, dir)
}

// ExpectedSHA256ForArch returns the pinned hash for a GOARCH.
func ExpectedSHA256ForArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return x64SHA256, nil
	case "arm64":
		return arm64SHA256, nil
	default:
		return "", fmt.Errorf("windriver: unsupported architecture %q", goarch)
	}
}

// HashFile returns the lowercase hex SHA-256 of path.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyFile checks that path has the expected SHA-256.
func VerifyFile(path, expected string) error {
	actual, err := HashFile(path)
	if err != nil {
		return fmt.Errorf("windriver: hash %s: %w", path, err)
	}
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("windriver: %s has sha256 %s, want %s", path, actual, expected)
	}
	return nil
}

func archDirFor(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x64", nil
	case "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("windriver: unsupported architecture %q", goarch)
	}
}

func (o Options) normalized() (Options, error) {
	if o.ServiceName == "" {
		o.ServiceName = ServiceName
	}
	if o.DriverPath == "" {
		path, err := DefaultDriverPath()
		if err != nil {
			return o, err
		}
		o.DriverPath = path
	}
	if o.SourcePath == "" {
		path, err := DefaultSourcePath()
		if err != nil {
			return o, err
		}
		o.SourcePath = path
	}
	if o.ExpectedSHA256 == "" {
		hash, err := ExpectedSHA256ForArch(runtime.GOARCH)
		if err != nil {
			return o, err
		}
		o.ExpectedSHA256 = hash
	}
	return o, nil
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package windriver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"ykvera/internal/winioctl"
)

// EnsureLoaded verifies the vendored driver, reuses an existing VeraCrypt
// service or installs the pinned driver, starts it and checks its version.
func EnsureLoaded(opts Options) (Status, error) {
	opts, err := opts.normalized()
	if err != nil {
		return Status{}, err
	}
	if err := VerifyFile(opts.SourcePath, opts.ExpectedSHA256); err != nil {
		return Status{}, err
	}

	m, err := mgr.Connect()
	if err != nil {
		return Status{}, fmt.Errorf("windriver: connect to service manager (run as administrator?): %w", err)
	}
	defer m.Disconnect()

	status := Status{ServiceName: opts.ServiceName, DriverPath: opts.DriverPath}

	existing, err := m.OpenService(opts.ServiceName)
	if err == nil {
		status.ServiceExists = true
		defer existing.Close()
		if err := startAndWait(existing); err != nil {
			return status, err
		}
		status.Running = true
		version, err := waitDriverVersion()
		if err != nil {
			return status, err
		}
		status.Version = version
		return status, checkVersion(version)
	}
	if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return status, fmt.Errorf("windriver: open service %s: %w", opts.ServiceName, err)
	}

	if err := copyFile(opts.SourcePath, opts.DriverPath); err != nil {
		return status, err
	}

	service, err := m.CreateService(opts.ServiceName, opts.DriverPath, mgr.Config{
		DisplayName:  opts.ServiceName,
		ServiceType:  windows.SERVICE_KERNEL_DRIVER,
		StartType:    windows.SERVICE_SYSTEM_START,
		ErrorControl: windows.SERVICE_ERROR_NORMAL,
	})
	if err != nil {
		cleanupCreated(m, opts)
		return status, fmt.Errorf("windriver: create service %s: %w", opts.ServiceName, err)
	}
	defer service.Close()
	status.ServiceExists = true

	if err := startAndWait(service); err != nil {
		cleanupCreated(m, opts)
		return status, err
	}
	status.Running = true

	version, err := waitDriverVersion()
	if err != nil {
		cleanupCreated(m, opts)
		return status, err
	}
	if err := checkVersion(version); err != nil {
		cleanupCreated(m, opts)
		return status, err
	}
	status.Version = version
	if err := writeOwnership(opts); err != nil {
		cleanupCreated(m, opts)
		return status, err
	}
	return status, nil
}

// Query reports whether the driver service exists and is running.
func Query(serviceName string) (Status, error) {
	if serviceName == "" {
		serviceName = ServiceName
	}
	status := Status{ServiceName: serviceName}
	driverPath, err := DefaultDriverPath()
	if err == nil {
		status.DriverPath = driverPath
	}

	m, err := mgr.Connect()
	if err != nil {
		return status, fmt.Errorf("windriver: connect to service manager: %w", err)
	}
	defer m.Disconnect()

	service, err := m.OpenService(serviceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return status, nil
	}
	if err != nil {
		return status, fmt.Errorf("windriver: open service %s: %w", serviceName, err)
	}
	defer service.Close()
	status.ServiceExists = true

	q, err := service.Query()
	if err != nil {
		return status, fmt.Errorf("windriver: query service %s: %w", serviceName, err)
	}
	status.Running = q.State == svc.Running
	if status.Running {
		if version, err := driverVersion(); err == nil {
			status.Version = version
		}
	}
	return status, nil
}

// Uninstall stops and deletes the driver service. It removes the driver file
// only when removeFile is true.
func Uninstall(serviceName string, removeFile bool) error {
	if serviceName == "" {
		serviceName = ServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("windriver: connect to service manager (run as administrator?): %w", err)
	}
	defer m.Disconnect()

	service, err := m.OpenService(serviceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("windriver: open service %s: %w", serviceName, err)
	}
	defer service.Close()

	_, _ = service.Control(svc.Stop)
	if err := service.Delete(); err != nil {
		return fmt.Errorf("windriver: delete service %s: %w", serviceName, err)
	}

	if removeFile {
		if path, err := DefaultDriverPath(); err == nil {
			_ = os.Remove(path)
		}
	}
	return nil
}

func startAndWait(service *mgr.Service) error {
	q, err := service.Query()
	if err != nil {
		return fmt.Errorf("windriver: query service: %w", err)
	}
	if q.State == svc.Running {
		return nil
	}

	if err := service.Start(); err != nil &&
		!errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("windriver: start service (run as administrator?): %w", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		q, err := service.Query()
		if err == nil {
			switch q.State {
			case svc.Running:
				return nil
			case svc.Stopped:
				return fmt.Errorf("windriver: service stopped after start (exit code %d)", q.Win32ExitCode)
			}
		}
		if time.Now().After(deadline) {
			return errors.New("windriver: timed out waiting for the driver service to start")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitDriverVersion() (uint32, error) {
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for {
		version, err := driverVersion()
		if err == nil {
			return version, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return 0, fmt.Errorf("windriver: driver device did not become ready: %w", lastErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func driverVersion() (uint32, error) {
	d, err := winioctl.Open()
	if err != nil {
		return 0, err
	}
	defer d.Close()
	return d.Version()
}

func checkVersion(version uint32) error {
	if version != winioctl.SupportedDriverVersion {
		return fmt.Errorf("%w: got 0x%04x, want 0x%04x",
			winioctl.ErrDriverVersion, version, winioctl.SupportedDriverVersion)
	}
	return nil
}

func copyFile(src, dst string) error {
	src = filepath.Clean(src)
	dst = filepath.Clean(dst)
	if src == dst {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("windriver: create driver directory: %w", err)
	}

	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("windriver: open source driver: %w", err)
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("windriver: create %s: %w", tmp, err)
	}

	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	if closeErr := out.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("windriver: copy driver: %w", copyErr)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("windriver: install driver to %s: %w", dst, err)
	}
	return nil
}

type ownership struct {
	Service      string `json:"service"`
	DriverPath   string `json:"driver_path"`
	Version      string `json:"version"`
	InstalledUTC string `json:"installed_utc"`
}

// Owned reports whether ykVera installed the driver (as opposed to reusing a
// pre-existing VeraCrypt installation).
func Owned() (bool, error) {
	_, ok, err := readOwnership()
	return ok, err
}

// UninstallOwned removes the driver only when ykVera installed it. A driver
// that was already present for VeraCrypt is left untouched.
func UninstallOwned() error {
	own, ok, err := readOwnership()
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}

	serviceName := own.Service
	if serviceName == "" {
		serviceName = ServiceName
	}
	driverPath := own.DriverPath
	if driverPath == "" {
		if path, err := DefaultDriverPath(); err == nil {
			driverPath = path
		}
	}

	if driverPath != "" {
		if _, err := os.Stat(driverPath); err == nil {
			expected, err := ExpectedSHA256ForArch(runtime.GOARCH)
			if err != nil {
				return err
			}
			actual, err := HashFile(driverPath)
			if err != nil {
				return err
			}
			if !strings.EqualFold(actual, expected) {
				return fmt.Errorf("windriver: refusing to remove %s: it is not the pinned ykVera driver", driverPath)
			}
		}
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("windriver: connect to service manager (run as administrator?): %w", err)
	}
	defer m.Disconnect()

	service, err := m.OpenService(serviceName)
	if err == nil {
		_, _ = service.Control(svc.Stop)
		if err := service.Delete(); err != nil {
			service.Close()
			return fmt.Errorf("windriver: delete service %s: %w", serviceName, err)
		}
		service.Close()
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return fmt.Errorf("windriver: open service %s: %w", serviceName, err)
	}

	if driverPath != "" {
		if err := os.Remove(driverPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("windriver: remove driver %s: %w", driverPath, err)
		}
	}
	return removeOwnership()
}

func ownershipPath() (string, error) {
	root := os.Getenv("ProgramData")
	if root == "" {
		root = os.Getenv("ALLUSERSPROFILE")
	}
	if root == "" {
		return "", errors.New("windriver: ProgramData is not set")
	}
	return filepath.Join(root, "ykVera", "driver-owned.json"), nil
}

func writeOwnership(opts Options) error {
	path, err := ownershipPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("windriver: create ownership directory: %w", err)
	}
	data, err := json.MarshalIndent(ownership{
		Service:      opts.ServiceName,
		DriverPath:   opts.DriverPath,
		Version:      fmt.Sprintf("0x%04x", winioctl.SupportedDriverVersion),
		InstalledUTC: time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("windriver: write ownership marker: %w", err)
	}
	return nil
}

func readOwnership() (ownership, bool, error) {
	path, err := ownershipPath()
	if err != nil {
		return ownership{}, false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ownership{}, false, nil
	}
	if err != nil {
		return ownership{}, false, err
	}
	var own ownership
	if err := json.Unmarshal(data, &own); err != nil {
		return ownership{}, false, fmt.Errorf("windriver: parse ownership marker: %w", err)
	}
	return own, true, nil
}

func removeOwnership() error {
	path, err := ownershipPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("windriver: remove ownership marker: %w", err)
	}
	return nil
}

func cleanupCreated(m *mgr.Mgr, opts Options) {
	if service, err := m.OpenService(opts.ServiceName); err == nil {
		_, _ = service.Control(svc.Stop)
		_ = service.Delete()
		_ = service.Close()
	}
	_ = os.Remove(opts.DriverPath)
}

//go:build windows

package windriver

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

func cleanupCreated(m *mgr.Mgr, opts Options) {
	if service, err := m.OpenService(opts.ServiceName); err == nil {
		_, _ = service.Control(svc.Stop)
		_ = service.Delete()
		_ = service.Close()
	}
	_ = os.Remove(opts.DriverPath)
}

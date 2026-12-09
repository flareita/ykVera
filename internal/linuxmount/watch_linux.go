// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package linuxmount

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// StartWatch starts WatchCommand for a mounted volume in a detached process
// of the running program, so the volume closes on Eject after this program
// exits.
func StartWatch(res Result, file string) error {
	if res.Loop == "" || res.MountPoint == "" {
		return errors.New("linuxmount: watch needs a mounted volume")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, WatchCommand, string(res.Loop), file)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap it while this program runs; after that, init does.
	go cmd.Wait()
	return nil
}

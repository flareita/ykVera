// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package linuxmount

import (
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"

	"ykvera/internal/udisks"
)

// WatchCommand is the hidden command of ykvera-linux and ykVera that runs
// Watch in a detached process: WatchCommand LOOP FILE.
const WatchCommand = "__watch"

// Timing of Watch; vars so tests can shorten them.
var (
	// watchGrace lets ykVera's own Unmount, which locks and detaches right
	// after unmounting, finish before Watch steps in.
	watchGrace = 2 * time.Second
	// watchPoll re-reads the state when no udisks signal arrives.
	watchPoll = 5 * time.Second
)

// Watch closes a mounted volume once something else unmounts it, so ejecting
// it in the file manager closes it as on macOS. The desktop sees only the
// unlocked filesystem (LoopRule hides the loop device), so its Eject unmounts
// that and stops. Watch then locks the volume and detaches the loop device,
// as Unmount does. It returns when loop is gone or backs another file.
// changes, from udisks.Client.Changes, wakes it early; nil means poll only.
func Watch(b Backend, loop dbus.ObjectPath, file string, changes <-chan struct{}) error {
	for {
		v, ok, err := volumeAt(b, loop, file)
		if err != nil || !ok {
			return err
		}
		if len(v.MountPoints) == 0 {
			time.Sleep(watchGrace)
			if v, ok, err = volumeAt(b, loop, file); err != nil || !ok {
				return err
			}
			if len(v.MountPoints) == 0 {
				return closeVolume(b, v)
			}
			continue
		}
		select {
		case <-changes:
		case <-time.After(watchPoll):
		}
	}
}

// volumeAt returns the volume on loop if it still backs file.
func volumeAt(b Backend, loop dbus.ObjectPath, file string) (udisks.Volume, bool, error) {
	vols, err := b.Volumes()
	if err != nil {
		return udisks.Volume{}, false, err
	}
	for _, v := range vols {
		if v.Loop == loop {
			return v, v.BackingFile == file, nil
		}
	}
	return udisks.Volume{}, false, nil
}

// closeVolume locks v if it is still unlocked and detaches its loop device.
func closeVolume(b Backend, v udisks.Volume) error {
	if err := lock(b, v); err != nil {
		return err
	}
	return deleteLoop(b, v.Loop)
}

// lock locks v. Another process (Watch, or ykVera's Unmount) may have locked
// it a moment earlier: that is not an error.
func lock(b Backend, v udisks.Volume) error {
	if v.Cleartext == "" {
		return nil
	}
	err := b.Lock(v.Loop)
	if err == nil {
		return nil
	}
	cur, ok, lerr := volumeAt(b, v.Loop, v.BackingFile)
	if lerr == nil && (!ok || cur.Cleartext == "") {
		return nil
	}
	return err
}

// RunWatch is WatchCommand: it connects to udisks and runs Watch.
func RunWatch(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: %s LOOP FILE", WatchCommand)
	}
	c, err := udisks.Connect()
	if err != nil {
		return err
	}
	defer c.Close()
	changes, stop, err := c.Changes()
	if err != nil {
		changes, stop = nil, func() {}
	}
	defer stop()
	return Watch(c, dbus.ObjectPath(args[0]), args[1], changes)
}

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package udisks

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

func bs(s string) []byte { return append([]byte(s), 0) }

func TestVolumesFrom(t *testing.T) {
	v := dbus.MakeVariant
	objs := objects{
		"/org/freedesktop/UDisks2/block_devices/loop0": {
			ifaceBlock:     {"Device": v(bs("/dev/loop0")), "ReadOnly": v(false), "CryptoBackingDevice": v(dbus.ObjectPath("/"))},
			ifaceLoop:      {"BackingFile": v(bs("/home/u/secret.hc")), "SetupByUID": v(uint32(1000))},
			ifaceEncrypted: {},
		},
		"/org/freedesktop/UDisks2/block_devices/dm_2d0": {
			ifaceBlock: {
				"Device":              v(bs("/dev/dm-0")),
				"CryptoBackingDevice": v(dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/loop0")),
				"IdType":              v("exfat"),
				"IdLabel":             v("YKVERA"),
			},
			ifaceFilesystem: {"MountPoints": v([][]byte{bs("/media/u/YKVERA")})},
		},
		// A locked volume on loop1.
		"/org/freedesktop/UDisks2/block_devices/loop1": {
			ifaceBlock: {"Device": v(bs("/dev/loop1")), "ReadOnly": v(true)},
			ifaceLoop:  {"BackingFile": v(bs("/home/u/other.hc")), "SetupByUID": v(uint32(1000))},
		},
		// An unused loop device: no backing file.
		"/org/freedesktop/UDisks2/block_devices/loop2": {
			ifaceBlock: {"Device": v(bs("/dev/loop2"))},
			ifaceLoop:  {"BackingFile": v([]byte{}), "SetupByUID": v(uint32(0))},
		},
		// A disk, not a loop.
		"/org/freedesktop/UDisks2/block_devices/sda1": {
			ifaceBlock: {"Device": v(bs("/dev/sda1")), "CryptoBackingDevice": v(dbus.ObjectPath("/"))},
		},
	}
	vols := volumesFrom(objs)
	if len(vols) != 2 {
		t.Fatalf("got %d volumes, want 2: %+v", len(vols), vols)
	}
	a, b := vols[0], vols[1]
	if a.LoopDevice != "/dev/loop0" || a.BackingFile != "/home/u/secret.hc" || a.SetupByUID != 1000 {
		t.Errorf("loop0: %+v", a)
	}
	if a.CleartextDevice != "/dev/dm-0" || a.IDType != "exfat" || a.IDLabel != "YKVERA" ||
		len(a.MountPoints) != 1 || a.MountPoints[0] != "/media/u/YKVERA" {
		t.Errorf("loop0 cleartext: %+v", a)
	}
	if b.LoopDevice != "/dev/loop1" || !b.ReadOnly || b.Cleartext != "" || b.MountPoints != nil {
		t.Errorf("loop1: %+v", b)
	}
}

func TestWrap(t *testing.T) {
	mk := func(name, msg string) error { return dbus.Error{Name: name, Body: []interface{}{msg}} }
	for _, tc := range []struct {
		err  error
		want error
	}{
		{mk(errPrefix+"NotAuthorizedCanObtain", "no"), ErrNotAuthorized},
		{mk(errPrefix+"NotAuthorized", "no"), ErrNotAuthorized},
		{mk(errPrefix+"DeviceBusy", "busy"), ErrDeviceBusy},
		{mk(errPrefix+"AlreadyMounted", "x"), ErrAlreadyMounted},
		{mk(errPrefix+"NotMounted", "x"), ErrNotMounted},
		{mk("org.freedesktop.DBus.Error.ServiceUnknown", "x"), ErrUnavailable},
		{&dbus.Error{Name: errPrefix + "DeviceBusy"}, ErrDeviceBusy},
	} {
		if got := wrap("op", tc.err); !errors.Is(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.err, got, tc.want)
		}
	}
	var ue *Error
	if got := wrap("unlock", mk(errPrefix+"Failed", "Failed to activate device")); !errors.As(got, &ue) ||
		ue.Message != "unlock: Failed to activate device" {
		t.Errorf("generic error: %v", got)
	}
	if wrap("op", nil) != nil {
		t.Error("nil error wrapped")
	}
}

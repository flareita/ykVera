// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package linuxmount

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"

	"ykvera/internal/udisks"
)

// watchBackend answers Volumes from a script, one state per call; the last
// state repeats.
type watchBackend struct {
	fakeBackend
	states  [][]udisks.Volume
	n       int
	lockErr error
}

func (w *watchBackend) Volumes() ([]udisks.Volume, error) {
	i := min(w.n, len(w.states)-1)
	w.n++
	return w.states[i], nil
}

func (w *watchBackend) Lock(p dbus.ObjectPath) error {
	w.log("lock")
	return w.lockErr
}

const watchedFile = "/home/u/vault.hc"

func vol(file string, cleartext bool, mounted bool) udisks.Volume {
	v := udisks.Volume{Loop: loopPath, BackingFile: file}
	if cleartext {
		v.Cleartext = clearPath
	}
	if mounted {
		v.MountPoints = []string{"/media/u/YKVERA"}
	}
	return v
}

func states(vs ...[]udisks.Volume) [][]udisks.Volume { return vs }
func one(v udisks.Volume) []udisks.Volume            { return []udisks.Volume{v} }

func TestWatch(t *testing.T) {
	mounted := one(vol(watchedFile, true, true))
	unmounted := one(vol(watchedFile, true, false))
	for _, tc := range []struct {
		name   string
		states [][]udisks.Volume
		want   string
	}{
		// The file manager unmounted it: Watch locks and detaches.
		{"ejected", states(mounted, mounted, unmounted, unmounted, nil), "lock,loop-delete"},
		// ykVera's Unmount closed it during the grace period.
		{"closed by ykVera", states(mounted, unmounted, nil), ""},
		// The desktop also locked it: only the loop device is left.
		{"locked by desktop", states(mounted, one(vol(watchedFile, false, false)), one(vol(watchedFile, false, false)), nil), "loop-delete"},
		// Remounted during the grace period: keep watching.
		{"remounted", states(mounted, unmounted, mounted, unmounted, unmounted, nil), "lock,loop-delete"},
		// The loop device now backs another file: not ours any more.
		{"loop reused", states(mounted, one(vol("/other.hc", true, false))), ""},
		{"gone", states(nil), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &watchBackend{states: tc.states}
			if err := Watch(b, loopPath, watchedFile, nil); err != nil {
				t.Fatal(err)
			}
			if got := b.sequence(); got != tc.want {
				t.Fatalf("calls %q, want %q", got, tc.want)
			}
		})
	}
}

// Another process locking first is not an error; a lock that failed while the
// volume stays unlocked is.
func TestWatchLockRace(t *testing.T) {
	unmounted := one(vol(watchedFile, true, false))
	locked := one(vol(watchedFile, false, false))
	b := &watchBackend{states: states(unmounted, unmounted, locked, nil), lockErr: errors.New("not unlocked")}
	if err := Watch(b, loopPath, watchedFile, nil); err != nil {
		t.Fatalf("lock race: %v", err)
	}
	b = &watchBackend{states: states(unmounted, unmounted, unmounted), lockErr: errors.New("device busy")}
	if err := Watch(b, loopPath, watchedFile, nil); err == nil {
		t.Fatal("a failed lock on a volume still unlocked was ignored")
	}
}

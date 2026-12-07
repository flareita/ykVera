// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package mount

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// State records one mounted volume so `unmount` and `list` can find it.
type State struct {
	Volume      string   `json:"volume"` // absolute path of the volume file
	PID         int      `json:"pid"`    // process serving the FUSE backing file
	Dev         string   `json:"dev"`    // whole-disk device from hdiutil
	MountPoints []string `json:"mount_points"`
	FuseDir     string   `json:"fuse_dir"`
	ReadOnly    bool     `json:"read_only"`
}

func stateDir() (string, error) {
	d := filepath.Join(os.TempDir(), fmt.Sprintf("ykvera-%d", os.Getuid()))
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, nil
}

func statePath(volume string) (string, error) {
	d, err := stateDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(volume))
	return filepath.Join(d, hex.EncodeToString(sum[:8])+".json"), nil
}

// Save writes s atomically.
func (s *State) Save() error {
	p, err := statePath(s.Volume)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Remove deletes the state file for s.
func (s *State) Remove() {
	if p, err := statePath(s.Volume); err == nil {
		os.Remove(p)
	}
}

// Alive reports whether the serving process still exists.
func (s *State) Alive() bool {
	return s.PID > 0 && syscall.Kill(s.PID, 0) == nil
}

// Load returns the state for a volume path, or os.ErrNotExist.
func Load(volume string) (*State, error) {
	p, err := statePath(volume)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// List returns all recorded mounts; stale entries (dead process) are removed.
func List() ([]*State, error) {
	d, err := stateDir()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(d, "*.json"))
	if err != nil {
		return nil, err
	}
	var out []*State
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s State
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		if !s.Alive() {
			os.Remove(f)
			continue
		}
		out = append(out, &s)
	}
	return out, nil
}

// Find resolves a volume path, device or mount point to a recorded mount.
func Find(target string) (*State, error) {
	abs, _ := filepath.Abs(target)
	all, err := List()
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if s.Volume == abs || s.Dev == target {
			return s, nil
		}
		for _, m := range s.MountPoints {
			if m == target || m == abs {
				return s, nil
			}
		}
	}
	return nil, errors.New("no ykvera mount matches " + target)
}

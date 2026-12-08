// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package linuxmount

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ProcessesUsing names the processes with a file, a working directory or a
// root under mountPoint, as "name (pid)". Only processes this user may
// inspect are seen, which covers the usual case of the user's own programs.
func ProcessesUsing(mountPoint string) []string {
	return processesUsing("/proc", mountPoint)
}

func processesUsing(procRoot, mountPoint string) []string {
	mountPoint = filepath.Clean(mountPoint)
	under := func(p string) bool {
		p = strings.TrimSuffix(p, " (deleted)")
		return p == mountPoint || strings.HasPrefix(p, mountPoint+"/")
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var out []string
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		dir := filepath.Join(procRoot, e.Name())
		if !usesPath(dir, under) {
			continue
		}
		name := e.Name()
		if comm, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
			name = strings.TrimSpace(string(comm))
		}
		out = append(out, name+" ("+e.Name()+")")
	}
	sort.Strings(out)
	return out
}

func usesPath(dir string, under func(string) bool) bool {
	for _, link := range []string{"cwd", "root", "exe"} {
		if target, err := os.Readlink(filepath.Join(dir, link)); err == nil && under(target) {
			return true
		}
	}
	fds, err := os.ReadDir(filepath.Join(dir, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil && under(target) {
			return true
		}
	}
	return false
}

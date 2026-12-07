// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package winmount

func notifyDriveAdded(string)       {}
func notifyDriveRemovedSync(string) {}
func notifyDriveRemovePending(int)  {}
func notifyDriveRemoveComplete(int) {}
func closeExplorerWindows(int) int  { return 0 }

// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "ykvera-win is Windows only")
	os.Exit(2)
}

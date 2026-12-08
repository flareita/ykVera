// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "ykvera-linux is Linux only")
	os.Exit(2)
}

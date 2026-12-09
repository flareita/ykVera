// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Not in the integration test binary: it runs in a container without the
// source tree.
//go:build !integration

package linuxmount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rule shipped in platform/linux and the copy in LoopRule must not drift.
func TestLoopRuleMatchesShippedFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "platform", "linux", LoopRuleName))
	if err != nil {
		t.Fatal(err)
	}
	ruleLine := func(s string) string {
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(line, "ACTION==") {
				return line
			}
		}
		return ""
	}
	if got, want := ruleLine(LoopRule), ruleLine(string(b)); got == "" || got != want {
		t.Fatalf("LoopRule rule line %q, shipped file %q", got, want)
	}
}

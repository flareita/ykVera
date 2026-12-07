// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"ykvera/internal/vc"
	"ykvera/internal/yk"
)

func guiInput(t *testing.T, req guiRequest, hidResponses []string) string {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.Write(b)
	sb.WriteByte('\n')
	for _, response := range hidResponses {
		line, err := json.Marshal(map[string]string{"hid_response": response})
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(line)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func guiLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid GUI output line %q: %v", line, err)
		}
		lines = append(lines, m)
	}
	return lines
}

func TestGUIShowPasswordUnavailable(t *testing.T) {
	req := guiRequest{Action: "show-password", File: "/nonexistent/vault.hc", Slot: 1, PIM: 1}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, nil)), &out); err != nil {
		t.Fatal(err)
	}

	lines := guiLines(t, out.String())
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want one response: %v", len(lines), lines)
	}
	if lines[0]["ok"] != false {
		t.Fatalf("response = %v, want a refusal", lines[0])
	}
	message, _ := lines[0]["error"].(string)
	if !strings.Contains(message, "command line") {
		t.Fatalf("error = %q, want a command-line-only message", message)
	}
	if _, ok := lines[0]["password"]; ok {
		t.Fatalf("response leaked a password: %v", lines[0])
	}
}

func constHIDResponse() []byte {
	return bytes.Repeat([]byte{0x5a}, 20)
}

func constPassword(_ []byte, phrase string) []byte {
	return yk.Password(constHIDResponse(), []byte(phrase))
}

func writeConstVolume(t *testing.T, path, phrase string, pim int) {
	t.Helper()
	err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, func([]byte) ([]byte, error) {
		return constPassword(nil, phrase), nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func openConstVolume(t *testing.T, path, phrase string, pim int) {
	t.Helper()
	v, err := vc.Open(path, pim, true, func([]byte) ([]byte, error) {
		return constPassword(nil, phrase), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
}

func TestGUIChangePasswordKeepsCurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeConstVolume(t, path, "old", 1)
	response := base64.StdEncoding.EncodeToString(constHIDResponse())

	req := guiRequest{
		Action: "change-password", File: path, Slot: 1, PIM: 1,
		Passphrase: "old",
	}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, []string{response, response})), &out); err != nil {
		t.Fatal(err)
	}
	lines := guiLines(t, out.String())
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 2 hid + response: %v", len(lines), lines)
	}
	if lines[2]["ok"] != true {
		t.Fatalf("response = %v, want ok", lines[2])
	}
	if _, ok := lines[2]["updated"]; ok {
		t.Fatalf("response = %v, a v2 volume must not be reported as updated", lines[2])
	}
	openConstVolume(t, path, "old", 1)
}

// The app's Change password sheet also updates a v1 volume, with one HID round
// trip per salt, and says so in the response.
func TestGUIChangePasswordUpdatesV1Volume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	legacy := func([]byte) ([]byte, error) {
		return yk.LegacyPassword(constHIDResponse(), []byte("old")), nil
	}
	opt := vc.CreateOptions{Size: 2*vc.HeaderGroupSize + vc.MinDataSize, PIM: 1, Quick: true}
	if err := vc.Create(path, opt, legacy); err != nil {
		t.Fatal(err)
	}
	response := base64.StdEncoding.EncodeToString(constHIDResponse())

	req := guiRequest{Action: "change-password", File: path, Slot: 1, PIM: 1, Passphrase: "old"}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, []string{response, response})), &out); err != nil {
		t.Fatal(err)
	}
	lines := guiLines(t, out.String())
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 2 hid + response: %v", len(lines), lines)
	}
	if lines[2]["ok"] != true || lines[2]["updated"] != true {
		t.Fatalf("response = %v, want ok and updated", lines[2])
	}
	openConstVolume(t, path, "old", 1)
	if _, err := vc.Open(path, 1, true, legacy); !errors.Is(err, vc.ErrBadHeader) {
		t.Fatalf("the v1 password still opens the volume (err=%v)", err)
	}
}

func TestGUIChangePasswordSetsNew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeConstVolume(t, path, "old", 1)
	response := base64.StdEncoding.EncodeToString(constHIDResponse())

	req := guiRequest{
		Action: "change-password", File: path, Slot: 1, PIM: 1,
		Passphrase: "old", NewPassphrase: "new",
	}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, []string{response, response})), &out); err != nil {
		t.Fatal(err)
	}
	lines := guiLines(t, out.String())
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 2 hid + response: %v", len(lines), lines)
	}
	if lines[2]["ok"] != true {
		t.Fatalf("response = %v, want ok", lines[2])
	}
	openConstVolume(t, path, "new", 1)
}

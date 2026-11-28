package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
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

func TestGUIShowPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	salt := raw[:64]
	response := base64.StdEncoding.EncodeToString(fakeYubiKeyResponse(salt))

	req := guiRequest{Action: "show-password", File: path, Slot: 1, PIM: 1, Passphrase: "pin"}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, []string{response})), &out); err != nil {
		t.Fatal(err)
	}

	lines := guiLines(t, out.String())
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want hid + response: %v", len(lines), lines)
	}
	if lines[0]["event"] != "hid" {
		t.Fatalf("first event = %v, want hid", lines[0])
	}
	if want := base64.StdEncoding.EncodeToString(salt); lines[0]["challenge"] != want {
		t.Fatalf("challenge = %v, want %s", lines[0]["challenge"], want)
	}
	if lines[1]["ok"] != true {
		t.Fatalf("response = %v, want ok", lines[1])
	}
	if want := string(fakePassword(salt, "pin")); lines[1]["password"] != want {
		t.Fatalf("password = %v, want %s", lines[1]["password"], want)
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
	openConstVolume(t, path, "old", 1)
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

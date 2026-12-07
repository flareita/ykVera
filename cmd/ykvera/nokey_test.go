// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ykvera/internal/vc"
)

// Tests for unlocking without the YubiKey (-no-yubikey, -new-no-yubikey).

const plainPassword = "correct horse battery staple"

func writePlainVolume(t *testing.T, path, pw string, pim int) {
	t.Helper()
	err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, constant([]byte(pw)))
	if err != nil {
		t.Fatal(err)
	}
}

func plainOpens(path, pw string, pim int) bool {
	v, err := vc.Open(path, pim, true, constant([]byte(pw)))
	if err != nil {
		return false
	}
	v.Close()
	return true
}

// forbidYubiKey fails the test if the YubiKey is asked.
func forbidYubiKey(t *testing.T) {
	t.Helper()
	old := challengeResponse
	challengeResponse = func(int, []byte, func()) ([]byte, error) {
		t.Fatal("the YubiKey was asked")
		return nil, errors.New("unreachable")
	}
	t.Cleanup(func() { challengeResponse = old })
}

func noKey(pim int) keyFlags { return keyFlags{slot: 1, pim: pim, noYubiKey: true} }

func TestMountWithoutYubiKeyOpensStockVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writePlainVolume(t, path, plainPassword, 1)
	before := headers(t, path)
	forbidYubiKey(t)
	prompts := stubPassphrase(t, plainPassword)

	vol, pw, updated, err := unlockForMount(path, noKey(1), false)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	defer clear(pw)
	if string(pw) != plainPassword || updated {
		t.Fatalf("password %q, updated %v", pw, updated)
	}
	if want := []string{"VeraCrypt password: "}; !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
	if !bytes.Equal(headers(t, path), before) {
		t.Fatal("mounting without the YubiKey changed the headers")
	}
}

// The password printed by show-password opens a ykvera volume without the key.
func TestMountWithoutYubiKeyRecoversYkveraVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	recovery := string(fakePassword(headerSalt(t, path), "pin"))
	forbidYubiKey(t)
	stubPassphrase(t, recovery)

	vol, pw, _, err := unlockForMount(path, noKey(1), true)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	clear(pw)
}

func TestMountWithoutYubiKeyWrongPasswordHints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "", 1)
	forbidYubiKey(t)
	stubPassphrase(t, "not the password")

	_, _, _, err := unlockForMount(path, noKey(1), true)
	if !errors.Is(err, vc.ErrBadHeader) || !strings.Contains(err.Error(), "unlock it with the YubiKey") {
		t.Fatalf("err = %v, want a bad header with the YubiKey hint", err)
	}
}

func TestMountWithoutYubiKeyRejectsKeyFlags(t *testing.T) {
	forbidYubiKey(t)
	for _, args := range [][]string{
		{"-no-yubikey", "-passphrase=pin", "vault.hc"},
		{"-no-yubikey", "-slot", "2", "vault.hc"},
	} {
		if _, err := mountVolume(args); err == nil || !strings.Contains(err.Error(), "-no-yubikey") {
			t.Fatalf("%q: err = %v, want a -no-yubikey conflict", args, err)
		}
	}
}

func TestReadVeraPasswordLimits(t *testing.T) {
	long := strings.Repeat("x", vc.MaxPasswordSize+1)
	for _, in := range []string{"", long} {
		stubPassphrase(t, in)
		if _, err := readVeraPassword("VeraCrypt password", false, readSecret); err == nil {
			t.Fatalf("password of %d bytes accepted", len(in))
		}
	}
	stubPassphrase(t, "a", "b")
	if _, err := readVeraPassword("New VeraCrypt password", true, readSecret); err == nil || !strings.Contains(err.Error(), "do not match") {
		t.Fatalf("err = %v, want a mismatch", err)
	}
	prompts := stubPassphrase(t, "same", "same")
	if _, err := readVeraPassword("New VeraCrypt password", true, readSecret); err != nil {
		t.Fatal(err)
	}
	want := []string{"New VeraCrypt password: ", "Repeat new VeraCrypt password: "}
	if !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
}

// Adopt: a stock VeraCrypt volume moves to the YubiKey.
func TestPasswdAdoptsWithoutYubiKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writePlainVolume(t, path, plainPassword, 1)
	stubYubiKey(t)
	stubPassphrase(t, plainPassword)

	if err := cmdPasswd([]string{"-no-yubikey", "-pim", "1", path}); err != nil {
		t.Fatal(err)
	}
	assertOpensWith(t, path, 1, "")
	if plainOpens(path, plainPassword, 1) {
		t.Fatal("the old password still opens the volume")
	}
}

// Release: a ykvera volume moves to a typed password.
func TestPasswdReleasesToPlainPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	stubYubiKey(t)
	prompts := stubPassphrase(t, "pin", plainPassword, plainPassword)

	if err := cmdPasswd([]string{"-passphrase", "-new-no-yubikey", "-pim", "1", path}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Passphrase: ", "New VeraCrypt password: ", "Repeat new VeraCrypt password: "}
	if !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
	if !plainOpens(path, plainPassword, 1) {
		t.Fatal("the new plain password does not open the volume")
	}
}

func TestPasswdPlainToPlain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writePlainVolume(t, path, "old password", 1)
	forbidYubiKey(t)
	stubPassphrase(t, "old password", plainPassword, plainPassword)

	if err := cmdPasswd([]string{"-no-yubikey", "-new-no-yubikey", "-pim", "1", path}); err != nil {
		t.Fatal(err)
	}
	if !plainOpens(path, plainPassword, 1) || plainOpens(path, "old password", 1) {
		t.Fatal("the password was not changed")
	}
}

func TestPasswdNoYubiKeyConflicts(t *testing.T) {
	forbidYubiKey(t)
	for _, args := range [][]string{
		{"-new-no-yubikey", "-new-passphrase", "vault.hc"},
		{"-new-no-yubikey", "-no-new-passphrase", "vault.hc"},
		{"-no-yubikey", "-passphrase=pin", "vault.hc"},
		{"-no-yubikey", "-old-password-stdin", "vault.hc"},
	} {
		if err := cmdPasswd(args); err == nil {
			t.Fatalf("%q accepted", args)
		}
	}
}

func assertNoHIDEvent(t *testing.T, lines []map[string]any) {
	t.Helper()
	for _, l := range lines {
		if l["event"] == "hid" {
			t.Fatalf("the helper asked the YubiKey: %v", l)
		}
	}
}

func TestGUIMountWithoutYubiKeyNeverAsksKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "", 1)
	req := guiRequest{Action: "mount", File: path, PIM: 1, NoYubiKey: true, Password: "wrong password"}
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, req, nil)), &out); err != nil {
		t.Fatal(err)
	}
	lines := guiLines(t, out.String())
	assertNoHIDEvent(t, lines)
	last := lines[len(lines)-1]
	if last["ok"] != false || !strings.Contains(last["error"].(string), "YubiKey") {
		t.Fatalf("response = %v, want a refusal with the YubiKey hint", last)
	}
}

func TestGUIRejectsBadNoYubiKeyRequests(t *testing.T) {
	for _, req := range []guiRequest{
		{Action: "mount", File: "/nonexistent", NoYubiKey: true},
		{Action: "mount", File: "/nonexistent", NoYubiKey: true, Password: "pw", Passphrase: "pin"},
		{Action: "create", File: "/nonexistent", Size: 1 << 20, NoYubiKey: true, Password: "pw"},
		{Action: "change-password", File: "/nonexistent", NewNoYubiKey: true},
		{Action: "change-password", File: "/nonexistent", NewNoYubiKey: true, NewPassword: "pw", RemovePassphrase: true},
	} {
		var out bytes.Buffer
		if err := runGUI(strings.NewReader(guiInput(t, req, nil)), &out); err != nil {
			t.Fatal(err)
		}
		lines := guiLines(t, out.String())
		assertNoHIDEvent(t, lines)
		if len(lines) != 1 || lines[0]["ok"] != false {
			t.Fatalf("%+v: response = %v, want a refusal", req, lines)
		}
	}
}

func TestGUIChangePasswordAdoptAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writePlainVolume(t, path, plainPassword, 1)

	// Adopt: the GUI answers one challenge for the new header.
	adopt := guiRequest{Action: "change-password", File: path, Slot: 1, PIM: 1, NoYubiKey: true, Password: plainPassword}
	resp := base64.StdEncoding.EncodeToString(constHIDResponse())
	var out bytes.Buffer
	if err := runGUI(strings.NewReader(guiInput(t, adopt, []string{resp})), &out); err != nil {
		t.Fatal(err)
	}
	lines := guiLines(t, out.String())
	if last := lines[len(lines)-1]; last["ok"] != true {
		t.Fatalf("adopt failed: %v", lines)
	}
	openConstVolume(t, path, "", 1)

	// Release: one challenge for the current header, none for the new one.
	release := guiRequest{Action: "change-password", File: path, Slot: 1, PIM: 1, NewNoYubiKey: true, NewPassword: "another long password"}
	out.Reset()
	if err := runGUI(strings.NewReader(guiInput(t, release, []string{resp})), &out); err != nil {
		t.Fatal(err)
	}
	lines = guiLines(t, out.String())
	if last := lines[len(lines)-1]; last["ok"] != true {
		t.Fatalf("release failed: %v", lines)
	}
	hid := 0
	for _, l := range lines {
		if l["event"] == "hid" {
			hid++
		}
	}
	if hid != 1 {
		t.Fatalf("%d HID requests, want 1", hid)
	}
	if !plainOpens(path, "another long password", 1) {
		t.Fatal("the new plain password does not open the volume")
	}
}

// copyTrueCryptFixture copies a TrueCrypt test volume (password
// "aaaaaaaaaaaa", RIPEMD-160, AES) to a temporary file.
func copyTrueCryptFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../internal/vc/testdata/tc_5-ripemd160-xts-aes")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.tc")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A TrueCrypt volume adopted directly with the YubiKey.
func TestPasswdAdoptsTrueCrypt(t *testing.T) {
	path := copyTrueCryptFixture(t)
	stubYubiKey(t)
	stubPassphrase(t, "aaaaaaaaaaaa")
	if err := cmdPasswd([]string{"-no-yubikey", path}); err != nil {
		t.Fatal(err)
	}
	assertOpensWith(t, path, 0, "")
}

// A TrueCrypt volume converted to a typed VeraCrypt password, then adopted
// with the YubiKey using that password.
func TestPasswdTrueCryptToPlainThenYubiKey(t *testing.T) {
	path := copyTrueCryptFixture(t)
	forbidYubiKey(t)
	stubPassphrase(t, "aaaaaaaaaaaa", plainPassword, plainPassword)
	if err := cmdPasswd([]string{"-no-yubikey", "-new-no-yubikey", path}); err != nil {
		t.Fatal(err)
	}
	if !plainOpens(path, plainPassword, 0) {
		t.Fatal("the new VeraCrypt password does not open the converted volume")
	}

	stubYubiKey(t)
	stubPassphrase(t, plainPassword)
	if err := cmdPasswd([]string{"-no-yubikey", path}); err != nil {
		t.Fatal(err)
	}
	assertOpensWith(t, path, 0, "")
}

// The app's flow on a TrueCrypt volume: TrueCrypt password → typed VeraCrypt
// password, then VeraCrypt password → YubiKey, both through the GUI protocol.
func TestGUITrueCryptToPlainThenYubiKey(t *testing.T) {
	path := copyTrueCryptFixture(t)
	run := func(req guiRequest, answers []string) {
		t.Helper()
		var out bytes.Buffer
		if err := runGUI(strings.NewReader(guiInput(t, req, answers)), &out); err != nil {
			t.Fatal(err)
		}
		lines := guiLines(t, out.String())
		if last := lines[len(lines)-1]; last["ok"] != true {
			t.Fatalf("%s failed: %v", req.Action, lines)
		}
	}
	run(guiRequest{Action: "change-password", File: path, Slot: 1, NoYubiKey: true, Password: "aaaaaaaaaaaa",
		NewNoYubiKey: true, NewPassword: plainPassword}, nil)
	if !plainOpens(path, plainPassword, 0) {
		t.Fatal("the new VeraCrypt password does not open the converted volume")
	}
	resp := base64.StdEncoding.EncodeToString(constHIDResponse())
	run(guiRequest{Action: "change-password", File: path, Slot: 1, NoYubiKey: true, Password: plainPassword}, []string{resp})
	openConstVolume(t, path, "", 0)
}

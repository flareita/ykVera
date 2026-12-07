// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ykvera/internal/mount"
	"ykvera/internal/vc"
	"ykvera/internal/yk"
)

func TestPassphraseFlagParsing(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		enabled  bool
		inline   string
		hasValue bool
		wantPos  []string
	}{
		{
			name:    "bare before FILE",
			args:    []string{"-passphrase", "vault.hc"},
			enabled: true,
			wantPos: []string{"vault.hc"},
		},
		{
			name:    "bare after FILE",
			args:    []string{"vault.hc", "-passphrase"},
			enabled: true,
			wantPos: []string{"vault.hc"},
		},
		{
			name:     "inline value",
			args:     []string{"-passphrase=s3cret", "vault.hc"},
			enabled:  true,
			inline:   "s3cret",
			hasValue: true,
			wantPos:  []string{"vault.hc"},
		},
		{
			name:     "inline value after FILE",
			args:     []string{"vault.hc", "-passphrase=s3cret"},
			enabled:  true,
			inline:   "s3cret",
			wantPos:  []string{"vault.hc"},
			hasValue: true,
		},
		{
			name:    "empty inline value prompts",
			args:    []string{"-passphrase=", "vault.hc"},
			enabled: true,
			wantPos: []string{"vault.hc"},
		},
		{
			name:    "explicit false disables",
			args:    []string{"-passphrase=false", "vault.hc"},
			wantPos: []string{"vault.hc"},
		},
		{
			name:    "absent",
			args:    []string{"vault.hc"},
			wantPos: []string{"vault.hc"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("mount", flag.ContinueOnError)
			var k keyFlags
			k.register(fs)
			pos := parseInterspersed(fs, tt.args)

			if got := k.passphrase.enabled(); got != tt.enabled {
				t.Errorf("enabled = %v, want %v", got, tt.enabled)
			}
			value, hasValue := k.passphrase.inline()
			if hasValue != tt.hasValue || value != tt.inline {
				t.Errorf("inline = (%q, %v), want (%q, %v)", value, hasValue, tt.inline, tt.hasValue)
			}
			if tt.hasValue && k.passphrase.String() == tt.inline {
				t.Errorf("String() leaks the passphrase %q", tt.inline)
			}
			if !reflect.DeepEqual(pos, tt.wantPos) {
				t.Errorf("positional args = %q, want %q", pos, tt.wantPos)
			}
		})
	}
}

func TestBarePassphraseDoesNotEatFile(t *testing.T) {
	fs := flag.NewFlagSet("mount", flag.ContinueOnError)
	var k keyFlags
	k.register(fs)

	// This is the regression: a value-taking flag would consume vault.hc as
	// the passphrase and leave the command without a FILE.
	pos := parseInterspersed(fs, []string{"-passphrase", "vault.hc"})
	if !k.passphrase.enabled() {
		t.Fatal("-passphrase was not enabled")
	}
	if len(pos) != 1 || pos[0] != "vault.hc" {
		t.Fatalf("positional args = %q, want [vault.hc]", pos)
	}
}

func TestPassphraseValue(t *testing.T) {
	tests := []struct {
		name       string
		passphrase optionalValue
		confirm    bool
		prompts    []string
		want       string
	}{
		{
			name:       "bare prompts once",
			passphrase: optionalValue{value: "true", set: true},
			confirm:    false,
			prompts:    []string{"Passphrase: "},
			want:       "hunter2",
		},
		{
			name:       "bare prompts twice when confirming",
			passphrase: optionalValue{value: "true", set: true},
			confirm:    true,
			prompts:    []string{"Passphrase: ", "Repeat passphrase: "},
			want:       "hunter2",
		},
		{
			name:       "empty inline prompts",
			passphrase: optionalValue{value: "", set: true},
			confirm:    false,
			prompts:    []string{"Passphrase: "},
			want:       "hunter2",
		},
		{
			name:       "inline value does not prompt",
			passphrase: optionalValue{value: "hunter2", set: true},
			confirm:    true,
			want:       "hunter2",
		},
		{
			name:       "explicit false does not prompt",
			passphrase: optionalValue{value: "false", set: true},
			confirm:    true,
			want:       "",
		},
		{
			name: "absent does not prompt",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k := keyFlags{passphrase: tt.passphrase}
			var prompts []string
			read := func(prompt string) ([]byte, error) {
				prompts = append(prompts, prompt)
				return []byte("hunter2"), nil
			}
			got, err := k.passphraseBytes(tt.confirm, read)
			if err != nil {
				t.Fatal(err)
			}
			defer clear(got)
			if string(got) != tt.want {
				t.Errorf("passphrase = %q, want %q", got, tt.want)
			}
			if !reflect.DeepEqual(prompts, tt.prompts) {
				t.Errorf("prompts = %q, want %q", prompts, tt.prompts)
			}
		})
	}
}

func TestPassphraseConfirmationMismatch(t *testing.T) {
	answers := []string{"one", "two"}
	read := func(string) ([]byte, error) {
		answer := answers[0]
		answers = answers[1:]
		return []byte(answer), nil
	}
	k := keyFlags{passphrase: optionalValue{value: "true", set: true}}
	if _, err := k.passphraseBytes(true, read); err == nil || err.Error() != "passphrases do not match" {
		t.Fatalf("got %v, want passphrase mismatch", err)
	}
}

func TestPassphraseReadError(t *testing.T) {
	wantErr := errors.New("no terminal")
	k := keyFlags{passphrase: optionalValue{value: "true", set: true}}
	read := func(string) ([]byte, error) { return nil, wantErr }
	if _, err := k.passphraseBytes(false, read); !errors.Is(err, wantErr) {
		t.Fatalf("got %v, want %v", err, wantErr)
	}
}

func fakeYubiKeyResponse(challenge []byte) []byte {
	response := make([]byte, 20)
	copy(response, challenge)
	return response
}

func fakePassword(challenge []byte, phrase string) []byte {
	return yk.Password(fakeYubiKeyResponse(challenge), []byte(phrase))
}

func writeTestVolume(t *testing.T, path, phrase string, pim int) {
	t.Helper()
	err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, func(challenge []byte) ([]byte, error) {
		return fakePassword(challenge, phrase), nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func stubYubiKey(t *testing.T) {
	t.Helper()
	old := challengeResponse
	challengeResponse = func(_ int, challenge []byte, _ func()) ([]byte, error) {
		return fakeYubiKeyResponse(challenge), nil
	}
	t.Cleanup(func() { challengeResponse = old })
}

func stubPassphrase(t *testing.T, answers ...string) *[]string {
	t.Helper()
	old := readSecret
	var prompts []string
	next := 0
	readSecret = func(prompt string) ([]byte, error) {
		prompts = append(prompts, prompt)
		if next >= len(answers) {
			t.Fatalf("unexpected passphrase prompt %q", prompt)
		}
		answer := answers[next]
		next++
		return []byte(answer), nil
	}
	t.Cleanup(func() { readSecret = old })
	return &prompts
}

func assertOpensWith(t *testing.T, path string, pim int, phrase string) {
	t.Helper()
	v, err := vc.Open(path, pim, true, func(challenge []byte) ([]byte, error) {
		return fakePassword(challenge, phrase), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
}

func TestPasswdKeepsCurrentPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	stubYubiKey(t)
	prompts := stubPassphrase(t, "pin")

	if err := cmdPasswd([]string{"-slot", "1", "-pim", "1", "-passphrase", path}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Passphrase: "}; !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
	assertOpensWith(t, path, 1, "pin")
}

func TestPasswdRemovesPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	stubYubiKey(t)
	prompts := stubPassphrase(t, "pin")

	if err := cmdPasswd([]string{"-slot", "1", "-pim", "1", "-passphrase", "-no-new-passphrase", path}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Passphrase: "}; !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
	assertOpensWith(t, path, 1, "")
}

func TestPasswdChangesPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "old", 1)
	stubYubiKey(t)
	prompts := stubPassphrase(t, "old", "new", "new")

	if err := cmdPasswd([]string{"-slot", "1", "-pim", "1", "-passphrase", "-new-passphrase", path}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Passphrase: ", "Passphrase: ", "Repeat passphrase: "}
	if !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
	assertOpensWith(t, path, 1, "new")
}

func TestCanonicalCommand(t *testing.T) {
	tests := []struct{ in, want string }{
		{"create", "create"},
		{"mount", "mount"},
		{"unmount", "unmount"},
		{"umount", "unmount"},
		{"dismount", "unmount"},
		{"list", "list"},
		{"ls", "list"},
		{"change-password", "change-password"},
		{"passwd", "change-password"},
		{"change", "change-password"},
		{"show-password", "show-password"},
		{"password", "show-password"},
		{"display-password", "show-password"},
		{"bench", "bench"},
		{"__serve", "__serve"},
		{"help", "help"},
		{"-h", "-h"},
		{"bogus", "bogus"},
	}
	for _, tt := range tests {
		if got := canonicalCommand(tt.in); got != tt.want {
			t.Errorf("canonicalCommand(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestConfirmReveal(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"exact", "REVEAL\n", false},
		{"surrounding spaces", "  REVEAL  \n", false},
		{"end of input", "REVEAL", false},
		{"lowercase", "reveal\n", true},
		{"empty", "\n", true},
		{"extra text", "REVEAL now\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := confirmReveal(strings.NewReader(tt.input), &out, "/tmp/vault.hc")
			if (err != nil) != tt.wantErr {
				t.Fatalf("confirmReveal() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !strings.Contains(out.String(), "Type REVEAL") {
				t.Fatalf("warning does not ask for REVEAL: %q", out.String())
			}
			if !strings.Contains(out.String(), "/tmp/vault.hc") {
				t.Fatalf("warning does not name the volume: %q", out.String())
			}
		})
	}
}

func writeLegacyVolume(t *testing.T, path, phrase string, pim int) {
	t.Helper()
	err := vc.Create(path, vc.CreateOptions{
		Size:  2*vc.HeaderGroupSize + vc.MinDataSize,
		PIM:   pim,
		Quick: true,
	}, func(challenge []byte) ([]byte, error) {
		return yk.LegacyPassword(fakeYubiKeyResponse(challenge), []byte(phrase)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countTouches replaces the YubiKey stub with one that counts challenges.
func countTouches(t *testing.T) *int {
	t.Helper()
	n := 0
	old := challengeResponse
	challengeResponse = func(_ int, challenge []byte, _ func()) ([]byte, error) {
		n++
		return fakeYubiKeyResponse(challenge), nil
	}
	t.Cleanup(func() { challengeResponse = old })
	return &n
}

func withPassphrase(phrase string) keyFlags {
	return keyFlags{slot: 1, pim: 1, passphrase: optionalValue{value: phrase, set: true}}
}

func TestShowPasswordHidesPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "master-secret", 1)
	stubYubiKey(t)

	pw, err := volumePassword(path, withPassphrase("master-secret"))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(pw)
	if strings.Contains(string(pw), "master-secret") {
		t.Fatalf("password %q contains the passphrase", pw)
	}
	if len(pw) != 64 {
		t.Fatalf("password is %d characters, want 64", len(pw))
	}
}

// headerSalt returns the salt of the primary header.
func headerSalt(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), b[:vc.SaltSize]...)
}

// headers returns the primary and backup headers as stored in the file.
func headers(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backup := len(b) - vc.HeaderGroupSize
	return append(append([]byte(nil), b[:vc.HeaderSize]...), b[backup:backup+vc.HeaderSize]...)
}

func legacyOpens(path, phrase string, pim int) bool {
	v, err := vc.Open(path, pim, true, func(challenge []byte) ([]byte, error) {
		return yk.LegacyPassword(fakeYubiKeyResponse(challenge), []byte(phrase)), nil
	})
	if err != nil {
		return false
	}
	v.Close()
	return true
}

// assertPasswordOpens checks that pw, as printed by show-password or handed
// to the mount server, opens the volume.
func assertPasswordOpens(t *testing.T, path string, pim int, pw []byte) {
	t.Helper()
	v, err := vc.Open(path, pim, true, constant(pw))
	if err != nil {
		t.Fatalf("the password does not open the volume: %v", err)
	}
	v.Close()
}

func TestShowPasswordUpdatesV1Volume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "master-secret", 1)
	salt := headerSalt(t, path)
	touches := countTouches(t)

	pw, err := volumePassword(path, withPassphrase("master-secret"))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(pw)
	if strings.Contains(string(pw), "master-secret") || len(pw) != 64 {
		t.Fatalf("password %q is not a v2 password", pw)
	}
	if *touches != 1 {
		t.Fatalf("YubiKey asked %d times, want 1", *touches)
	}
	assertPasswordOpens(t, path, 1, pw)
	if legacyOpens(path, "master-secret", 1) {
		t.Fatal("the v1 password still opens the volume")
	}
	if !bytes.Equal(headerSalt(t, path), salt) {
		t.Fatal("the update changed the salt")
	}
}

func TestShowPasswordLeavesMountedV1VolumeAlone(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "master-secret", 1)
	st := &mount.State{Volume: path, PID: os.Getpid()}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	stubYubiKey(t)

	pw, err := volumePassword(path, withPassphrase("master-secret"))
	if err == nil {
		t.Fatalf("a password was returned for a mounted v1 volume: %q", pw)
	}
	if !strings.Contains(err.Error(), "unmount") || strings.Contains(err.Error(), "master-secret") {
		t.Fatalf("error = %v", err)
	}
	if !legacyOpens(path, "master-secret", 1) {
		t.Fatal("a mounted volume was changed")
	}
}

func TestOpenLegacyVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	stubYubiKey(t)

	vol, pw, legacy, err := openVolume(path, withPassphrase("pin"), true)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	clear(pw)
	if !legacy {
		t.Fatal("legacy volume not reported as legacy")
	}
}

func TestOpenWrongPassphraseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	stubYubiKey(t)

	if _, _, _, err := openVolume(path, withPassphrase("nope"), true); !errors.Is(err, vc.ErrBadHeader) {
		t.Fatalf("got %v, want ErrBadHeader", err)
	}
}

func TestPasswdMigratesLegacyVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	stubYubiKey(t)
	stubPassphrase(t, "pin")

	if err := cmdPasswd([]string{"-slot", "1", "-pim", "1", "-passphrase", path}); err != nil {
		t.Fatal(err)
	}
	assertOpensWith(t, path, 1, "pin")
	_, err := vc.Open(path, 1, true, func(challenge []byte) ([]byte, error) {
		return yk.LegacyPassword(fakeYubiKeyResponse(challenge), []byte("pin")), nil
	})
	if !errors.Is(err, vc.ErrBadHeader) {
		t.Fatalf("legacy password still opens the migrated volume (err=%v)", err)
	}
}

func TestLegacyVolumeWithoutPassphraseNeedsNoMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "", 1)
	stubYubiKey(t)

	vol, pw, legacy, err := openVolume(path, keyFlags{slot: 1, pim: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	clear(pw)
	if legacy {
		t.Fatal("a volume without passphrase was reported as legacy")
	}
}

func TestMountUpdatesV1Volume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	salt := headerSalt(t, path)
	touches := countTouches(t)

	vol, pw, updated, err := unlockForMount(path, withPassphrase("pin"), false)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	defer clear(pw)
	if !updated {
		t.Fatal("the v1 volume was not updated")
	}
	if *touches != 1 {
		t.Fatalf("YubiKey asked %d times, want 1", *touches)
	}
	if strings.Contains(string(pw), "pin") {
		t.Fatalf("mount password %q contains the passphrase", pw)
	}
	assertPasswordOpens(t, path, 1, pw)
	assertOpensWith(t, path, 1, "pin")
	if legacyOpens(path, "pin", 1) {
		t.Fatal("the v1 password still opens the updated volume")
	}
	if !bytes.Equal(headerSalt(t, path), salt) {
		t.Fatal("the update changed the salt")
	}
}

func TestReadOnlyMountLeavesV1Volume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	before := headers(t, path)
	stubYubiKey(t)

	vol, pw, updated, err := unlockForMount(path, withPassphrase("pin"), true)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	defer clear(pw)
	if updated || !bytes.Equal(headers(t, path), before) {
		t.Fatal("a read-only mount changed the volume")
	}
	assertPasswordOpens(t, path, 1, pw)
}

func TestMountLeavesV2VolumeAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeTestVolume(t, path, "pin", 1)
	before := headers(t, path)
	stubYubiKey(t)

	vol, pw, updated, err := unlockForMount(path, withPassphrase("pin"), false)
	if err != nil {
		t.Fatal(err)
	}
	vol.Close()
	clear(pw)
	if updated || !bytes.Equal(headers(t, path), before) {
		t.Fatal("mounting a v2 volume changed its headers")
	}
}

// writeBackupHeader rewrites the backup header of a v1 volume in v2, with the
// given salt, as if an update or a password change stopped between the two
// header writes.
func writeBackupHeader(t *testing.T, path, phrase string, newSalt bool) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, vc.HeaderSize)
	if _, err := f.ReadAt(raw, 0); err != nil {
		t.Fatal(err)
	}
	salt := vc.Salt(raw)
	oldKey := vc.HeaderKey(yk.LegacyPassword(fakeYubiKeyResponse(salt), []byte(phrase)), salt, 1)
	h, err := vc.DecryptHeader(raw, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	if newSalt {
		if _, err := rand.Read(h.Salt[:]); err != nil {
			t.Fatal(err)
		}
	}
	newKey := vc.HeaderKey(fakePassword(h.Salt[:], phrase), h.Salt[:], 1)
	backup, err := vc.EncryptHeader(h, newKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(backup, fi.Size()-vc.HeaderGroupSize); err != nil {
		t.Fatal(err)
	}
}

// An update stopped between the two header writes leaves the backup in v2 and
// the primary in v1, with the same salt. The next mount must finish it.
func TestInterruptedUpdateIsFinishedByTheNextMount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	writeBackupHeader(t, path, "pin", false)
	stubYubiKey(t)

	vol, pw, updated, err := unlockForMount(path, withPassphrase("pin"), false)
	if err != nil {
		t.Fatalf("mount after an interrupted update: %v", err)
	}
	vol.Close()
	clear(pw)
	if !updated {
		t.Fatal("the interrupted update was not finished")
	}
	v, err := vc.Open(path, 1, true, func(challenge []byte) ([]byte, error) {
		return fakePassword(challenge, "pin"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.UsedBackup || legacyOpens(path, "pin", 1) {
		t.Fatal("the primary header is still v1")
	}
}

// A password change stopped between the two header writes leaves the backup in
// v2 with a new salt and the primary in v1. The volume must still open, and
// change-password must finish the job.
func TestInterruptedPasswordChangeStillOpens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.hc")
	writeLegacyVolume(t, path, "pin", 1)
	writeBackupHeader(t, path, "pin", true)

	stubYubiKey(t)
	vol, pw, _, err := openVolume(path, withPassphrase("pin"), true)
	if err != nil {
		t.Fatalf("open after an interrupted password change: %v", err)
	}
	vol.Close()
	clear(pw)

	stubPassphrase(t, "pin")
	if err := cmdPasswd([]string{"-slot", "1", "-pim", "1", "-passphrase", path}); err != nil {
		t.Fatalf("change-password after an interrupted password change: %v", err)
	}
	v, err := vc.Open(path, 1, true, func(challenge []byte) ([]byte, error) {
		return fakePassword(challenge, "pin"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.UsedBackup {
		t.Fatal("the primary header was not repaired")
	}
}

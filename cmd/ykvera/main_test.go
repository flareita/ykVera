package main

import (
	"bytes"
	"errors"
	"flag"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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

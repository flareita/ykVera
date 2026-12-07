// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

package winmount

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"ykvera/internal/vc"
	"ykvera/internal/winioctl"
)

// scriptedReader answers prompts in order and records them.
func scriptedReader(answers ...string) (func(string) ([]byte, error), *[]string) {
	var prompts []string
	return func(prompt string) ([]byte, error) {
		prompts = append(prompts, prompt)
		if len(answers) == 0 {
			return nil, errors.New("no more input")
		}
		a := answers[0]
		answers = answers[1:]
		return []byte(a), nil
	}, &prompts
}

func TestReadPlainPassword(t *testing.T) {
	read, prompts := scriptedReader("secret")
	pw, err := ReadPlainPassword("VeraCrypt password", false, read)
	if err != nil || string(pw) != "secret" {
		t.Fatalf("got %q, %v", pw, err)
	}
	if want := []string{"VeraCrypt password: "}; !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}
}

func TestReadPlainPasswordConfirm(t *testing.T) {
	read, prompts := scriptedReader("secret", "secret")
	pw, err := ReadPlainPassword("New VeraCrypt password", true, read)
	if err != nil || string(pw) != "secret" {
		t.Fatalf("got %q, %v", pw, err)
	}
	want := []string{"New VeraCrypt password: ", "Repeat new VeraCrypt password: "}
	if !reflect.DeepEqual(*prompts, want) {
		t.Fatalf("prompts = %q, want %q", *prompts, want)
	}

	read, _ = scriptedReader("secret", "other")
	if _, err := ReadPlainPassword("New VeraCrypt password", true, read); err == nil || !strings.Contains(err.Error(), "do not match") {
		t.Fatalf("mismatch: %v", err)
	}
}

func TestReadPlainPasswordLimits(t *testing.T) {
	read, _ := scriptedReader("")
	if _, err := ReadPlainPassword("VeraCrypt password", false, read); err == nil {
		t.Fatal("empty password accepted")
	}
	read, _ = scriptedReader(strings.Repeat("x", vc.MaxPasswordSize+1))
	if _, err := ReadPlainPassword("VeraCrypt password", false, read); err == nil {
		t.Fatal("too long password accepted")
	}
	if err := CheckPlainPassword([]byte(strings.Repeat("x", vc.MaxPasswordSize))); err != nil {
		t.Fatalf("maximum length rejected: %v", err)
	}
}

func TestNoYubiKeyHint(t *testing.T) {
	for _, base := range []error{vc.ErrBadHeader, winioctl.ErrWrongPassword} {
		err := NoYubiKeyHint(base)
		if !errors.Is(err, base) || !strings.Contains(err.Error(), "YubiKey") {
			t.Fatalf("hint for %v = %v", base, err)
		}
	}
	other := errors.New("disk on fire")
	if NoYubiKeyHint(other) != other {
		t.Fatal("unrelated error changed")
	}
	if NoYubiKeyHint(nil) != nil {
		t.Fatal("nil error changed")
	}
}

func TestYubiKeyHint(t *testing.T) {
	const hint = "Tick the box."
	for _, base := range []error{vc.ErrBadHeader, winioctl.ErrWrongPassword} {
		err := YubiKeyHint(base, hint)
		if !errors.Is(err, base) || !strings.HasSuffix(err.Error(), hint) {
			t.Fatalf("hint for %v = %v", base, err)
		}
	}
	if YubiKeyHint(vc.ErrBadHeader, "") != vc.ErrBadHeader {
		t.Fatal("empty hint changed the error")
	}
	other := errors.New("disk on fire")
	if YubiKeyHint(other, hint) != other {
		t.Fatal("unrelated error changed")
	}
	if YubiKeyHint(nil, hint) != nil {
		t.Fatal("nil error changed")
	}
}

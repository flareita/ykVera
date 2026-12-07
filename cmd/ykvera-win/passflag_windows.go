// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import "errors"

// passphraseFlag is -passphrase, given bare (prompt) or as -passphrase=VALUE
// (use VALUE), as in the macOS CLI. The flag package calls Set("true") for a
// bare flag, so "true" and "" mean "prompt". -passphrase=false disables it.
type passphraseFlag struct {
	value string
	set   bool
}

func (p *passphraseFlag) String() string {
	if p.set {
		return "set"
	}
	return ""
}

func (p *passphraseFlag) Set(v string) error {
	p.value = v
	p.set = true
	return nil
}

func (p *passphraseFlag) IsBoolFlag() bool { return true }

// enabled reports whether the flag was given and not explicitly disabled.
func (p *passphraseFlag) enabled() bool { return p.set && p.value != "false" }

// inline returns the value given as -passphrase=VALUE.
func (p *passphraseFlag) inline() (string, bool) {
	if p.enabled() && p.value != "" && p.value != "true" {
		return p.value, true
	}
	return "", false
}

// read returns the passphrase: nil when the flag is off, the inline value,
// or the value prompted through read, twice if confirm is set. An inline
// value is never confirmed. The caller must clear the result.
func (p *passphraseFlag) read(prompt string, confirm bool, read func(string) ([]byte, error)) ([]byte, error) {
	if !p.enabled() {
		return nil, nil
	}
	if v, ok := p.inline(); ok {
		return []byte(v), nil
	}
	phrase, err := read(prompt + ": ")
	if err != nil {
		return nil, err
	}
	if confirm {
		again, err := read("Repeat " + lowerFirst(prompt) + ": ")
		if err != nil {
			clear(phrase)
			return nil, err
		}
		match := string(again) == string(phrase)
		clear(again)
		if !match {
			clear(phrase)
			return nil, errors.New("passphrases do not match")
		}
	}
	return phrase, nil
}

func lowerFirst(s string) string {
	if s == "" || s[0] < 'A' || s[0] > 'Z' {
		return s
	}
	return string(s[0]+('a'-'A')) + s[1:]
}

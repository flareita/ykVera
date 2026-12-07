// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"flag"
	"io"
	"reflect"
	"testing"
)

func parsePassphrase(t *testing.T, args ...string) *passphraseFlag {
	t.Helper()
	var p passphraseFlag
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(&p, "passphrase", "")
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return &p
}

func scripted(answers ...string) (func(string) ([]byte, error), *[]string) {
	var prompts []string
	return func(prompt string) ([]byte, error) {
		prompts = append(prompts, prompt)
		a := answers[0]
		answers = answers[1:]
		return []byte(a), nil
	}, &prompts
}

func TestPassphraseFlag(t *testing.T) {
	never := func(string) ([]byte, error) { t.Fatal("prompted"); return nil, nil }

	if got, err := parsePassphrase(t).read("Passphrase", true, never); err != nil || got != nil {
		t.Fatalf("absent flag = %q, %v", got, err)
	}
	if got, err := parsePassphrase(t, "-passphrase=false").read("Passphrase", false, never); err != nil || got != nil {
		t.Fatalf("-passphrase=false = %q, %v", got, err)
	}
	if got, err := parsePassphrase(t, "-passphrase=s3cret word").read("Passphrase", true, never); err != nil || string(got) != "s3cret word" {
		t.Fatalf("inline = %q, %v", got, err)
	}

	read, prompts := scripted("abc")
	p := parsePassphrase(t, "-passphrase", "FILE")
	if got, err := p.read("Current passphrase", false, read); err != nil || string(got) != "abc" {
		t.Fatalf("bare = %q, %v", got, err)
	}
	if !reflect.DeepEqual(*prompts, []string{"Current passphrase: "}) {
		t.Fatalf("prompts = %q", *prompts)
	}

	read, prompts = scripted("abc", "abc")
	if got, err := parsePassphrase(t, "-passphrase").read("Passphrase", true, read); err != nil || string(got) != "abc" {
		t.Fatalf("confirmed = %q, %v", got, err)
	}
	if !reflect.DeepEqual(*prompts, []string{"Passphrase: ", "Repeat passphrase: "}) {
		t.Fatalf("prompts = %q", *prompts)
	}

	read, _ = scripted("abc", "abd")
	if _, err := parsePassphrase(t, "-passphrase").read("Passphrase", true, read); err == nil {
		t.Fatal("mismatch accepted")
	}
}

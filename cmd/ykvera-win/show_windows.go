// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"ykvera/internal/vc"
	"ykvera/internal/winmount"
)

func cmdShowPassword(args []string) error {
	fs := flag.NewFlagSet("show-password", flag.ExitOnError)
	slot := fs.Int("slot", 1, "YubiKey slot (1 or 2)")
	pim := fs.Int("pim", 0, "VeraCrypt PIM")
	var passphrase passphraseFlag
	fs.Var(&passphrase, "passphrase", "current passphrase (prompted; -passphrase=VALUE to pass it directly)")
	fs.Parse(args)

	pos := fs.Args()
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one FILE")
	}
	if *slot != 1 && *slot != 2 {
		return fmt.Errorf("slot must be 1 or 2, got %d", *slot)
	}
	if err := validatePIM(*pim); err != nil {
		return err
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("show-password needs an interactive terminal: run it directly in a console")
	}

	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	if err := confirmReveal(abs); err != nil {
		return err
	}

	phrase, err := passphrase.read("Passphrase", false, readSecret)
	if err != nil {
		return err
	}
	defer clear(phrase)

	salt, err := winmount.ReadSalt(abs)
	if err != nil {
		return err
	}
	unlocker := winmount.NewPassphraseUnlocker(*slot, phrase, func() {
		fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
	})
	defer unlocker.Close()

	v2, err := unlocker.V2(salt)
	if err != nil {
		return err
	}
	defer clear(v2)

	vol, err := vc.Open(abs, *pim, true, constantPassword(v2))
	if err == nil {
		vol.Close()
		printPassword(v2)
		return nil
	}
	if len(phrase) == 0 || !errors.Is(err, vc.ErrBadHeader) {
		return err
	}

	v1, err := unlocker.V1(salt)
	if err != nil {
		return err
	}
	defer clear(v1)
	vol, err = vc.Open(abs, *pim, true, constantPassword(v1))
	if err != nil {
		return err
	}
	vol.Close()

	if mounted, err := volumeMounted(abs); err != nil {
		return err
	} else if mounted {
		return fmt.Errorf("%s needs a quick update before its password can be shown: unmount it and retry", abs)
	}
	if err := vc.ReencryptHeaders(abs, *pim, constantPassword(v1), constantPassword(v2)); err != nil {
		return fmt.Errorf("cannot show the password: updating %s from password format v1 to v2 failed: %w", abs, err)
	}
	fmt.Fprintf(os.Stderr, "Updated %s from password format v1 to v2.\n", abs)
	printPassword(v2)
	return nil
}

func confirmReveal(path string) error {
	fmt.Fprintf(os.Stderr, "WARNING: this prints the VeraCrypt password for:\n  %s\n\n"+
		"Anyone who sees it can open the volume without the YubiKey.\n"+
		"It will be shown on this terminal and may remain in the scrollback.\n\n"+
		"Type REVEAL to continue, or anything else to cancel: ", path)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && len(line) == 0 {
		return err
	}
	if strings.TrimSpace(line) != "REVEAL" {
		return errors.New("cancelled: the password was not shown")
	}
	return nil
}

func printPassword(password []byte) {
	fmt.Fprintln(os.Stderr, "VeraCrypt password for this volume (anyone with it can open the volume):")
	fmt.Println(string(password))
	fmt.Fprintln(os.Stderr, "Clear the terminal scrollback when you are done.")
}

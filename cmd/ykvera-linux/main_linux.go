// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"ykvera/internal/linuxmount"
	"ykvera/internal/udisks"
	"ykvera/internal/winmount"
	"ykvera/internal/yk"
)

const usage = `ykvera-linux - ykvera for Linux (udisks2 + dm-crypt)

Usage:
  ykvera-linux mount           [flags] FILE
  ykvera-linux unmount         [-force] FILE|MOUNTPOINT|DEVICE
  ykvera-linux list
  ykvera-linux status
  ykvera-linux create          [flags] FILE
  ykvera-linux change-password [flags] FILE
  ykvera-linux show-password   [flags] FILE
  ykvera-linux hid-diagnose

Mount flags:
  -slot N         YubiKey slot (default 1)
  -pim N          VeraCrypt PIM (default 0)
  -passphrase     ask for an additional passphrase
                  (-passphrase=VALUE passes it directly)
  -no-yubikey     unlock with a typed VeraCrypt password instead of the
                  YubiKey: stock VeraCrypt and TrueCrypt volumes, or recovery
                  with the password from show-password. Not with -slot or
                  -passphrase
  -ro             mount read-only

Create flags:
  -size N         volume size such as 500M or 20G (required)
  -cipher NAME    aes, serpent or twofish (default aes)
  -fs NAME        exfat or ext4 (default exfat)
  -label NAME     volume label (default YKVERA)
  -quick          skip encrypted-zero fill
  -no-format      create the container only
  -slot N         YubiKey slot (default 1)
  -pim N          VeraCrypt PIM (default 0)
  -passphrase     ask for an additional passphrase, twice
                  (-passphrase=VALUE passes it directly)

Change-password flags:
  -slot N                YubiKey slot (default 1)
  -pim N                 current PIM (default 0)
  -passphrase            ask for the current passphrase
                         (-passphrase=VALUE passes it directly)
  -new-passphrase        set a new passphrase (prompted twice)
  -no-new-passphrase     remove the passphrase
  -new-pim N             new PIM (default: keep)
  -no-yubikey            the current password is a typed VeraCrypt password,
                         prompted, not the YubiKey (adopt a volume)
  -old-password-stdin    like -no-yubikey, but read it from stdin
  -new-no-yubikey        set a typed VeraCrypt password (prompted twice)
                         instead of the YubiKey: the volume no longer needs it

Volumes are mounted by udisks2 under /media/$USER (or /run/media/$USER), in
the active local session, without root.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "mount":
		err = cmdMount(os.Args[2:])
	case "unmount", "umount", "dismount":
		err = cmdUnmount(os.Args[2:])
	case "list", "ls":
		err = cmdList(os.Args[2:])
	case "status":
		err = cmdStatus()
	case "create":
		err = cmdCreate(os.Args[2:])
	case "change-password", "passwd", "change":
		err = cmdChangePassword(os.Args[2:])
	case "show-password", "password", "display-password":
		err = cmdShowPassword(os.Args[2:])
	case linuxmount.WatchCommand: // started by mount, see linuxmount.Watch
		err = linuxmount.RunWatch(os.Args[2:])
	case "hid-diagnose":
		err = cmdHIDDiagnose(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ykvera-linux:", err)
		os.Exit(1)
	}
}

func connect() (*udisks.Client, error) {
	c, err := udisks.Connect()
	if err != nil {
		return nil, err
	}
	return c, nil
}

func cmdMount(args []string) error {
	fs := flag.NewFlagSet("mount", flag.ExitOnError)
	slot := fs.Int("slot", 1, "YubiKey slot (1 or 2)")
	pim := fs.Int("pim", 0, "VeraCrypt PIM")
	var passphrase passphraseFlag
	fs.Var(&passphrase, "passphrase", "add a passphrase (prompted; -passphrase=VALUE to pass it directly)")
	noYubiKey := fs.Bool("no-yubikey", false, "unlock with a typed VeraCrypt password instead of the YubiKey (stock VeraCrypt volumes, recovery)")
	readOnly := fs.Bool("ro", false, "mount read-only")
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
	if *noYubiKey {
		if passphrase.enabled() {
			return errors.New("-no-yubikey cannot be combined with -passphrase: type the whole VeraCrypt password instead")
		}
		if flagGiven(fs, "slot") {
			return errors.New("-no-yubikey cannot be combined with -slot")
		}
	}
	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}

	var phrase, plain []byte
	switch {
	case *noYubiKey:
		plain, err = winmount.ReadPlainPassword("VeraCrypt password", false, readSecret)
		if err != nil {
			return err
		}
		defer clear(plain)
	case passphrase.enabled():
		phrase, err = passphrase.read("Passphrase", false, readSecret)
		if err != nil {
			return err
		}
		defer clear(phrase)
	}

	client, err := connect()
	if err != nil {
		return err
	}
	defer client.Close()

	opts := linuxmount.Options{Path: abs, PIM: *pim, ReadOnly: *readOnly, Backend: client}
	if *noYubiKey {
		// The YubiKey is never asked and the volume is never changed.
		opts.Password = plain
		result, err := linuxmount.Mount(opts)
		if err != nil {
			return linuxmount.NoYubiKeyHint(err)
		}
		printMounted(abs, result)
		return nil
	}

	unlocker := winmount.NewPassphraseUnlocker(*slot, phrase, touchPrompt)
	defer unlocker.Close()
	opts.PasswordFunc = unlocker.V2
	if len(phrase) > 0 {
		opts.LegacyPasswordFunc = unlocker.V1
	}
	result, err := linuxmount.Mount(opts)
	if err != nil {
		return err
	}
	if result.Updated {
		fmt.Fprintf(os.Stderr, "Updated %s from password format v1 to v2.\n", abs)
	} else if result.Legacy && !*readOnly {
		fmt.Fprintf(os.Stderr, "warning: could not update %s from password format v1 to v2.\n", abs)
	}
	printMounted(abs, result)
	return nil
}

func touchPrompt() { fmt.Fprintln(os.Stderr, "Touch your YubiKey.") }

func printMounted(abs string, result linuxmount.Result) {
	fmt.Printf("Mounted %s at %s\n", abs, result.MountPoint)
	if err := linuxmount.StartWatch(result, abs); err != nil {
		fmt.Fprintf(os.Stderr, "warning: ejecting the volume in the file manager will not close it: %v\n", err)
	}
	if result.TrueCrypt {
		fmt.Fprintln(os.Stderr, "note: this is a TrueCrypt volume. change-password -no-yubikey converts it to VeraCrypt and moves it to the YubiKey.")
	}
}

func cmdUnmount(args []string) error {
	fs := flag.NewFlagSet("unmount", flag.ExitOnError)
	force := fs.Bool("force", false, "unmount even if files are open")
	fs.Parse(args)

	pos := fs.Args()
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one FILE, MOUNTPOINT or DEVICE")
	}
	client, err := connect()
	if err != nil {
		return err
	}
	defer client.Close()

	v, err := linuxmount.Find(client, pos[0])
	if err != nil {
		return err
	}
	if err := linuxmount.Unmount(client, v, *force); err != nil {
		if errors.Is(err, linuxmount.ErrFilesOpen) && len(v.MountPoints) > 0 {
			if procs := linuxmount.ProcessesUsing(v.MountPoints[0]); len(procs) > 0 {
				return fmt.Errorf("%w; used by: %s. Close them, or retry with -force", err, strings.Join(procs, ", "))
			}
			return fmt.Errorf("%w. Close them, or retry with -force", err)
		}
		return err
	}
	fmt.Printf("Unmounted %s\n", v.BackingFile)
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	fs.Parse(args)
	if len(fs.Args()) != 0 {
		fs.Usage()
		return errors.New("list takes no arguments")
	}
	client, err := connect()
	if err != nil {
		return err
	}
	defer client.Close()

	vols, err := linuxmount.List(client)
	if err != nil {
		return err
	}
	if len(vols) == 0 {
		fmt.Println("No volumes mounted.")
		return nil
	}
	fmt.Printf("%-28s %-11s %-6s %s\n", "MOUNT POINT", "DEVICE", "FS", "VOLUME")
	for _, v := range vols {
		mp := "(not mounted)"
		if len(v.MountPoints) > 0 {
			mp = v.MountPoints[0]
		}
		if v.ReadOnly {
			mp += " (ro)"
		}
		fmt.Printf("%-28s %-11s %-6s %s\n", mp, v.CleartextDevice, v.IDType, v.BackingFile)
	}
	return nil
}

func cmdStatus() error {
	client, err := connect()
	if err != nil {
		fmt.Printf("udisks2: %v\n", err)
	} else {
		fmt.Printf("udisks2: version %s\n", client.Version())
		client.Close()
	}
	if linuxmount.TcryptEnabled() {
		fmt.Printf("VeraCrypt in udisks: enabled (%s)\n", linuxmount.TcryptConf)
	} else {
		fmt.Printf("VeraCrypt in udisks: disabled; enable it once with: sudo touch %s && sudo systemctl restart udisks2\n", linuxmount.TcryptConf)
	}
	if linuxmount.LoopRuleInstalled() {
		fmt.Printf("Desktop automount of volumes: off (%s)\n", linuxmount.LoopRulePath)
	} else {
		fmt.Printf("Desktop automount of volumes: on, the desktop may ask for the password too; install %s (see the README)\n", linuxmount.LoopRuleName)
	}
	if yk.Present() {
		fmt.Println("YubiKey: connected")
	} else {
		fmt.Println("YubiKey: not found (hid-diagnose explains why)")
	}
	return nil
}

func cmdHIDDiagnose(args []string) error {
	fs := flag.NewFlagSet("hid-diagnose", flag.ExitOnError)
	fs.Parse(args)
	if len(fs.Args()) != 0 {
		fs.Usage()
		return errors.New("hid-diagnose takes no arguments")
	}
	fmt.Print(yk.Diagnose())
	return nil
}

func readSecret(prompt string) ([]byte, error) {
	fmt.Fprint(os.Stderr, prompt)
	defer fmt.Fprintln(os.Stderr)
	return term.ReadPassword(int(os.Stdin.Fd()))
}

// flagGiven reports whether name was set on the command line.
func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

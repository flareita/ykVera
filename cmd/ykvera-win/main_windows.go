// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"

	"ykvera/internal/windriver"
	"ykvera/internal/winioctl"
	"ykvera/internal/winmount"
	"ykvera/internal/yk"
)

const usage = `ykvera-win - Windows driver front end for ykvera

Usage:
  ykvera-win mount           [flags] FILE
  ykvera-win unmount         [-force] DRIVE
  ykvera-win list
  ykvera-win status
  ykvera-win create          [flags] FILE
  ykvera-win change-password [flags] FILE
  ykvera-win show-password   [flags] FILE
  ykvera-win install-driver  [-driver PATH]
  ykvera-win uninstall-driver
  ykvera-win hid-diagnose

Mount flags:
  -drive D        drive letter (default: first free)
  -slot N         YubiKey slot (default 1)
  -pim N          VeraCrypt PIM (default 0)
  -passphrase     ask for an additional passphrase
                  (-passphrase=VALUE passes it directly)
  -no-yubikey     unlock with a typed VeraCrypt password instead of the
                  YubiKey: stock VeraCrypt volumes, or recovery with the
                  password from show-password. Not with -slot or -passphrase
  -ro             mount read-only
  -label NAME     volume label
  -backup         open with the backup header
  -driver PATH    path to the pinned veracrypt.sys
  -no-install     do not install/start the driver, use the running one

Create flags:
  -size N         volume size such as 500M or 20G (required)
  -cipher NAME    aes, serpent or twofish (default aes)
  -fs NAME        exfat or ntfs (default exfat)
  -label NAME     volume label (default YKVERA)
  -quick          skip encrypted-zero fill
  -no-format      create the container only
  -slot N         YubiKey slot (default 1)
  -pim N          VeraCrypt PIM (default 0)
  -passphrase     ask for an additional passphrase, twice
                  (-passphrase=VALUE passes it directly)
  -driver PATH    path to the pinned veracrypt.sys
  -no-install     use the running driver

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
	case "unmount":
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
	case "install-driver":
		err = cmdInstallDriver(os.Args[2:])
	case "uninstall-driver":
		err = cmdUninstallDriver(os.Args[2:])
	case "hid-diagnose":
		err = cmdHIDDiagnose(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ykvera-win:", err)
		os.Exit(1)
	}
}

func cmdMount(args []string) error {
	fs := flag.NewFlagSet("mount", flag.ExitOnError)
	drive := fs.String("drive", "", "drive letter (default: first free)")
	slot := fs.Int("slot", 1, "YubiKey slot (1 or 2)")
	pim := fs.Int("pim", 0, "VeraCrypt PIM")
	var passphrase passphraseFlag
	fs.Var(&passphrase, "passphrase", "add a passphrase (prompted; -passphrase=VALUE to pass it directly)")
	noYubiKey := fs.Bool("no-yubikey", false, "unlock with a typed VeraCrypt password instead of the YubiKey (stock VeraCrypt volumes, recovery)")
	readOnly := fs.Bool("ro", false, "mount read-only")
	label := fs.String("label", "", "volume label")
	backup := fs.Bool("backup", false, "open with the backup header")
	driverPath := fs.String("driver", "", "path to veracrypt.sys")
	noInstall := fs.Bool("no-install", false, "use the running driver")
	fs.Parse(args)

	pos := fs.Args()
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one FILE")
	}
	if *slot != 1 && *slot != 2 {
		return fmt.Errorf("slot must be 1 or 2, got %d", *slot)
	}
	if *pim < 0 {
		return fmt.Errorf("PIM must not be negative")
	}
	if *noYubiKey {
		if passphrase.enabled() {
			return errors.New("-no-yubikey cannot be combined with -passphrase: type the whole VeraCrypt password instead")
		}
		if flagGiven(fs, "slot") {
			return errors.New("-no-yubikey cannot be combined with -slot")
		}
	}

	driveNo, err := parseDrive(*drive)
	if err != nil {
		return err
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

	driver, err := openDriver(*noInstall, *driverPath)
	if err != nil {
		return err
	}
	defer driver.Close()

	opts := winmount.Options{
		Path:            abs,
		PIM:             *pim,
		DriveNo:         driveNo,
		ReadOnly:        *readOnly,
		Label:           *label,
		UseBackupHeader: *backup,
		Driver:          driver,
	}
	if *noYubiKey {
		// The YubiKey is never asked and the volume is never changed.
		opts.Password = plain
		result, err := winmount.Mount(opts)
		if err != nil {
			return winmount.NoYubiKeyHint(err)
		}
		printMounted(abs, result)
		return nil
	}

	unlocker := winmount.NewPassphraseUnlocker(*slot, phrase, func() {
		fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
	})
	defer unlocker.Close()
	var legacy winmount.PasswordFunc
	if len(phrase) > 0 {
		legacy = unlocker.V1
	}

	opts.PasswordFunc = unlocker.V2
	opts.LegacyPasswordFunc = legacy
	result, err := winmount.Mount(opts)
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

func printMounted(abs string, result winmount.Result) {
	fmt.Printf("Mounted %s at %s\n", abs, result.DriveLetter)
	if result.MacFilesystem != "" {
		fmt.Fprintln(os.Stderr, "warning: "+winmount.MacFilesystemWarning(result.MacFilesystem, result.DriveLetter))
	}
}

func cmdUnmount(args []string) error {
	fs := flag.NewFlagSet("unmount", flag.ExitOnError)
	force := fs.Bool("force", false, "detach even if files are open")
	fs.Parse(args)

	pos := fs.Args()
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one DRIVE")
	}
	driveNo, err := parseDrive(pos[0])
	if err != nil {
		return err
	}

	driver, err := winioctl.Open()
	if err != nil {
		return err
	}
	defer driver.Close()

	if err := winmount.Unmount(driver, driveNo, *force); err != nil {
		return err
	}
	fmt.Printf("Unmounted %s\n", strings.ToUpper(string(rune('A'+driveNo)))+":")
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	raw := fs.Bool("raw", false, "print the driver mounted-drive mask")
	fs.Parse(args)
	if len(fs.Args()) != 0 {
		fs.Usage()
		return errors.New("list takes no positional arguments")
	}

	driver, err := winioctl.Open()
	if err != nil {
		return err
	}
	defer driver.Close()

	volumes, err := winmount.List(driver)
	if err != nil {
		return err
	}
	if *raw {
		mask, err := driver.MountedMask()
		if err != nil {
			return err
		}
		fmt.Printf("mounted mask: 0x%08x\n", mask)
	}
	if len(volumes) == 0 {
		fmt.Println("No ykvera volumes mounted.")
		return nil
	}
	fmt.Printf("%-5s %-12s %s\n", "DRIVE", "LABEL", "VOLUME")
	for _, volume := range volumes {
		fmt.Printf("%-5s %-12s %s\n", volume.DriveLetter, volume.Label, volume.Volume)
	}
	return nil
}

func cmdInstallDriver(args []string) error {
	fs := flag.NewFlagSet("install-driver", flag.ExitOnError)
	driverPath := fs.String("driver", "", "path to veracrypt.sys")
	fs.Parse(args)
	if len(fs.Args()) != 0 {
		fs.Usage()
		return errors.New("install-driver takes no positional arguments")
	}
	status, err := windriver.EnsureLoaded(windriver.Options{SourcePath: *driverPath})
	if err != nil {
		return err
	}
	fmt.Printf("driver running, version 0x%04x (service %s)\n", status.Version, status.ServiceName)
	return nil
}

func cmdUninstallDriver(args []string) error {
	fs := flag.NewFlagSet("uninstall-driver", flag.ExitOnError)
	fs.Parse(args)
	if len(fs.Args()) != 0 {
		fs.Usage()
		return errors.New("uninstall-driver takes no arguments")
	}
	owned, err := windriver.Owned()
	if err != nil {
		return err
	}
	if !owned {
		fmt.Println("No ykVera-owned driver to remove.")
		return nil
	}
	if err := windriver.UninstallOwned(); err != nil {
		return err
	}
	fmt.Println("Removed the ykVera-owned driver.")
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

func cmdStatus() error {
	status, err := windriver.Query("")
	if err != nil {
		return err
	}
	fmt.Printf("service %s: exists=%v running=%v\n", status.ServiceName, status.ServiceExists, status.Running)

	driver, err := winioctl.Open()
	if err != nil {
		return err
	}
	defer driver.Close()
	version, err := driver.Version()
	if err != nil {
		return err
	}
	fmt.Printf("driver version: 0x%04x (expected 0x%04x)\n", version, winioctl.SupportedDriverVersion)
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

func parseDrive(value string) (int, error) {
	if value == "" {
		return -1, nil
	}
	value = strings.TrimSpace(strings.ToUpper(value))
	value = strings.TrimRight(value, `\`)
	value = strings.TrimSuffix(value, ":")
	if len(value) == 1 && value[0] >= 'A' && value[0] <= 'Z' {
		return int(value[0] - 'A'), nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n > 25 {
		return 0, fmt.Errorf("invalid drive %q", value)
	}
	return n, nil
}

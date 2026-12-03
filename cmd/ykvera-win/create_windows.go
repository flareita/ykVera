//go:build windows

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ykvera/internal/vc"
	"ykvera/internal/windriver"
	"ykvera/internal/winformat"
	"ykvera/internal/winioctl"
	"ykvera/internal/winmount"
)

func cmdCreate(args []string) error {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	sizeText := fs.String("size", "", "volume size such as 500M or 20G")
	cipherName := fs.String("cipher", "aes", "cipher: aes, serpent or twofish")
	fsName := fs.String("fs", "exfat", "filesystem: exfat or ntfs")
	label := fs.String("label", "YKVERA", "volume label")
	quick := fs.Bool("quick", false, "skip encrypted-zero fill")
	noFormat := fs.Bool("no-format", false, "create the container only")
	slot := fs.Int("slot", 1, "YubiKey slot (1 or 2)")
	pim := fs.Int("pim", 0, "VeraCrypt PIM")
	passphrase := fs.Bool("passphrase", false, "ask for an additional passphrase")
	driverPath := fs.String("driver", "", "path to veracrypt.sys")
	noInstall := fs.Bool("no-install", false, "use the running driver")
	fs.Parse(args)

	pos := fs.Args()
	if len(pos) != 1 || *sizeText == "" {
		fs.Usage()
		return errors.New("need -size and exactly one FILE")
	}
	if *slot != 1 && *slot != 2 {
		return fmt.Errorf("slot must be 1 or 2, got %d", *slot)
	}
	if err := validatePIM(*pim); err != nil {
		return err
	}
	size, err := parseSize(*sizeText)
	if err != nil {
		return err
	}
	cipher, err := vc.ParseCipher(strings.ToLower(*cipherName))
	if err != nil {
		return err
	}
	filesystem := strings.ToLower(strings.TrimSpace(*fsName))
	if filesystem != "exfat" && filesystem != "ntfs" {
		return fmt.Errorf("filesystem must be exfat or ntfs")
	}

	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err == nil {
		return fmt.Errorf("%s already exists", abs)
	}

	var phrase []byte
	if *passphrase {
		phrase, err = readSecret("Passphrase: ")
		if err != nil {
			return err
		}
		confirm, err := readSecret("Repeat passphrase: ")
		if err != nil {
			clear(phrase)
			return err
		}
		if string(confirm) != string(phrase) {
			clear(confirm)
			clear(phrase)
			return errors.New("passphrases do not match")
		}
		clear(confirm)
		defer clear(phrase)
	}

	var captured []byte
	defer clear(captured)

	unlocker := winmount.NewPassphraseUnlocker(*slot, phrase, func() {
		fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
	})
	defer unlocker.Close()

	pass := func(salt []byte) ([]byte, error) {
		password, err := unlocker.V2(salt)
		if err == nil {
			captured = append([]byte(nil), password...)
		}
		return password, err
	}

	lastPct := -1
	err = vc.Create(abs, vc.CreateOptions{
		Size:   size,
		PIM:    *pim,
		Cipher: cipher,
		Quick:  *quick,
		Progress: func(done, total int64) {
			pct := int(done * 100 / total)
			if pct != lastPct {
				lastPct = pct
				fmt.Fprintf(os.Stderr, "\rWriting volume: %3d%%", pct)
			}
		},
	}, pass)
	if lastPct >= 0 {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil {
		return err
	}
	if *noFormat {
		fmt.Printf("Created %s (%s-XTS, no filesystem)\n", abs, cipher)
		return nil
	}

	driver, err := openDriver(*noInstall, *driverPath)
	if err != nil {
		return err
	}
	defer driver.Close()

	result, err := winmount.Mount(winmount.Options{
		Path:     abs,
		Password: captured,
		PIM:      *pim,
		Driver:   driver,
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "Formatting %s as %s...\n", result.DriveLetter, filesystem)
	if err := winformat.Volume(result.DriveLetter, filesystem, *label); err != nil {
		_ = driver.Unmount(result.DriveNo, true)
		return err
	}
	if err := driver.Unmount(result.DriveNo, false); err != nil {
		return err
	}
	fmt.Printf("Created %s (%s-XTS, %s)\n", abs, cipher, filesystem)
	return nil
}

func cmdChangePassword(args []string) error {
	fs := flag.NewFlagSet("change-password", flag.ExitOnError)
	slot := fs.Int("slot", 1, "YubiKey slot (1 or 2)")
	pim := fs.Int("pim", 0, "current PIM")
	passphrase := fs.Bool("passphrase", false, "ask for the current passphrase")
	newPassphrase := fs.Bool("new-passphrase", false, "set a new passphrase")
	noNewPassphrase := fs.Bool("no-new-passphrase", false, "remove the passphrase")
	newPIMFlag := fs.Int("new-pim", 0, "new PIM")
	noYubiKey := fs.Bool("no-yubikey", false, "the current password is a typed VeraCrypt password, not the YubiKey (prompted; adopt an existing volume)")
	oldStdin := fs.Bool("old-password-stdin", false, "like -no-yubikey, but read the current password from stdin")
	newNoYubiKey := fs.Bool("new-no-yubikey", false, "set a typed VeraCrypt password instead of the YubiKey (prompted twice); the volume will no longer need the key")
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
	if *newPassphrase && *noNewPassphrase {
		return errors.New("-new-passphrase and -no-new-passphrase are mutually exclusive")
	}
	if *oldStdin && *passphrase {
		return errors.New("-old-password-stdin cannot be combined with -passphrase")
	}
	if *oldStdin && *noYubiKey {
		return errors.New("-old-password-stdin and -no-yubikey are mutually exclusive")
	}
	if *noYubiKey && *passphrase {
		return errors.New("-no-yubikey cannot be combined with -passphrase: type the whole VeraCrypt password instead")
	}
	if *newNoYubiKey && (*newPassphrase || *noNewPassphrase) {
		return errors.New("-new-no-yubikey cannot be combined with -new-passphrase or -no-new-passphrase")
	}

	newPIM := *pim
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "new-pim" {
			newPIM = *newPIMFlag
		}
	})
	if err := validatePIM(newPIM); err != nil {
		return fmt.Errorf("new %w", err)
	}

	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	if mounted, err := volumeMounted(abs); err != nil {
		return err
	} else if mounted {
		return fmt.Errorf("%s is mounted, unmount it first", abs)
	}

	// The current password is read before the new one.
	var oldPhrase []byte
	var oldFn vc.PasswordFunc
	var oldUnlocker *winmount.PassphraseUnlocker
	oldPlain := *oldStdin || *noYubiKey
	if oldPlain {
		var password []byte
		if *oldStdin {
			password, err = readPasswordLine()
		} else {
			password, err = winmount.ReadPlainPassword("Current VeraCrypt password", false, readSecret)
		}
		if err != nil {
			return err
		}
		oldPhrase = password
		oldFn = constantPassword(password)
	} else {
		if *passphrase {
			oldPhrase, err = readSecret("Current passphrase: ")
			if err != nil {
				return err
			}
		}
		oldUnlocker = winmount.NewPassphraseUnlocker(*slot, oldPhrase, func() {
			fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
		})
		defer oldUnlocker.Close()
		oldFn = vc.PasswordFunc(oldUnlocker.V2)
	}
	defer clear(oldPhrase)

	var newPhrase []byte
	var newFn vc.PasswordFunc
	switch {
	case *newNoYubiKey:
		pw, err := winmount.ReadPlainPassword("New VeraCrypt password", true, readSecret)
		if err != nil {
			return err
		}
		if len(pw) < winmount.WeakPasswordSize {
			fmt.Fprintf(os.Stderr, "warning: the new password is shorter than %d characters; VeraCrypt considers such passwords weak\n", winmount.WeakPasswordSize)
		}
		defer clear(pw)
		newFn = constantPassword(pw)
	case *newPassphrase:
		newPhrase, err = readSecret("New passphrase: ")
		if err != nil {
			return err
		}
		confirm, err := readSecret("Repeat new passphrase: ")
		if err != nil {
			clear(newPhrase)
			return err
		}
		if string(confirm) != string(newPhrase) {
			clear(confirm)
			clear(newPhrase)
			return errors.New("passphrases do not match")
		}
		clear(confirm)
	case *noNewPassphrase:
		newPhrase = nil
	case oldPlain:
		newPhrase = nil // adoption: switch to the YubiKey-only password
	default:
		newPhrase = append([]byte(nil), oldPhrase...)
	}
	defer clear(newPhrase)

	if newFn == nil {
		newUnlocker := winmount.NewPassphraseUnlocker(*slot, newPhrase, func() {
			fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
		})
		defer newUnlocker.Close()
		newFn = vc.PasswordFunc(newUnlocker.V2)
	}

	rekey := func(fn vc.PasswordFunc) error {
		err := vc.Rekey(abs, *pim, fn, newPIM, newFn)
		if oldPlain {
			err = winmount.NoYubiKeyHint(err)
		}
		return err
	}
	err = rekey(oldFn)
	updated := false
	if err != nil && oldUnlocker != nil && len(oldPhrase) > 0 && errors.Is(err, vc.ErrBadHeader) {
		if legacyErr := rekey(vc.PasswordFunc(oldUnlocker.V1)); legacyErr == nil {
			updated = true
		} else {
			return err
		}
	} else if err != nil {
		return err
	}
	if updated {
		fmt.Fprintf(os.Stderr, "Updated %s from password format v1 to v2.\n", abs)
	}
	fmt.Fprintln(os.Stderr, "Password changed: new salt generated, data untouched.")
	switch {
	case *newNoYubiKey && !oldPlain:
		fmt.Fprintln(os.Stderr, "The volume no longer needs the YubiKey: the VeraCrypt password alone opens it.")
	case !*newNoYubiKey && oldPlain:
		fmt.Fprintln(os.Stderr, "The volume now needs the YubiKey; the old password no longer opens it.")
	}
	return nil
}

func openDriver(noInstall bool, sourcePath string) (*winioctl.Driver, error) {
	if driver, err := winioctl.Open(); err == nil {
		if err := driver.CheckVersion(); err == nil {
			return driver, nil
		}
		driver.Close()
	}
	if noInstall {
		return nil, errors.New("driver is not running")
	}
	if _, err := windriver.EnsureLoaded(windriver.Options{SourcePath: sourcePath}); err != nil {
		return nil, err
	}
	driver, err := winioctl.Open()
	if err != nil {
		return nil, err
	}
	if err := driver.CheckVersion(); err != nil {
		driver.Close()
		return nil, err
	}
	return driver, nil
}

func volumeMounted(path string) (bool, error) {
	driver, err := winioctl.Open()
	if err != nil {
		return false, nil
	}
	defer driver.Close()

	volumes, err := winmount.List(driver)
	if err != nil {
		return false, err
	}
	target := filepath.Clean(path)
	for _, volume := range volumes {
		if strings.EqualFold(filepath.Clean(volume.Volume), target) {
			return true, nil
		}
	}
	return false, nil
}

func readPasswordLine() ([]byte, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		return nil, errors.New("no password on standard input")
	}
	if len(line) > vc.MaxPasswordSize {
		return nil, fmt.Errorf("password is longer than %d bytes", vc.MaxPasswordSize)
	}
	return []byte(line), nil
}

func constantPassword(password []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) {
		return append([]byte(nil), password...), nil
	}
}

func validatePIM(pim int) error {
	if pim < 0 || pim > vc.MaxPIM {
		return fmt.Errorf("PIM must be between 0 and %d", vc.MaxPIM)
	}
	return nil
}

func parseSize(value string) (int64, error) {
	mult := int64(1)
	u := strings.ToUpper(strings.TrimSpace(value))
	u = strings.TrimSuffix(u, "B")
	switch {
	case strings.HasSuffix(u, "K"):
		mult, u = 1<<10, strings.TrimSuffix(u, "K")
	case strings.HasSuffix(u, "M"):
		mult, u = 1<<20, strings.TrimSuffix(u, "M")
	case strings.HasSuffix(u, "G"):
		mult, u = 1<<30, strings.TrimSuffix(u, "G")
	case strings.HasSuffix(u, "T"):
		mult, u = 1<<40, strings.TrimSuffix(u, "T")
	}
	n, err := strconv.ParseInt(u, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("bad size %q", value)
	}
	return n * mult, nil
}

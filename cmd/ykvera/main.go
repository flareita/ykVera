// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Command ykvera creates and mounts VeraCrypt volumes unlocked with YubiKey
// HMAC-SHA1 challenge-response instead of a typed password.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"ykvera/internal/mount"
	"ykvera/internal/vc"
	"ykvera/internal/yk"
)

const usage = `ykvera - VeraCrypt volumes unlocked by a YubiKey (HMAC-SHA1 challenge-response)

Usage:
  ykvera create          [flags] FILE   create and format a new volume
  ykvera mount           [flags] FILE   unlock and mount (runs in the background)
  ykvera unmount         [-force] FILE|MOUNTPOINT|DEV
  ykvera list                           show mounted volumes
  ykvera change-password [flags] FILE   change password/PIM, or adopt an existing volume
  ykvera show-password   [flags] FILE   print the password for stock VeraCrypt (interactive terminal only)
  ykvera bench                          measure cipher speed on this machine

Aliases:
  passwd, change = change-password
  password, display-password = show-password
  umount, dismount = unmount
  ls = list

Common flags:
  -slot N         YubiKey slot holding the HMAC-SHA1 secret (default 1)
  -passphrase[=V] second factor, combined with the response (prompted if V is omitted)
  -pim N          VeraCrypt PIM (default 0 = 500000 PBKDF2 iterations)

Without a YubiKey (mount, change-password):
  -no-yubikey     unlock with a typed VeraCrypt password: stock VeraCrypt
                  volumes, or recovery with the password from show-password
  -new-no-yubikey (change-password) switch the volume to a typed password

Run "ykvera <command> -h" for command flags.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	raw := os.Args[1]
	var err error
	switch cmd, args := canonicalCommand(raw), os.Args[2:]; cmd {
	case "create":
		err = cmdCreate(args)
	case "mount":
		err = cmdMount(args)
	case "unmount":
		err = cmdUnmount(args)
	case "list":
		err = cmdList()
	case "change-password":
		err = cmdPasswd(args)
	case "show-password":
		err = cmdPassword(args)
	case "bench":
		err = cmdBench()
	case "__serve":
		err = cmdServe(args)
	case "__gui":
		err = cmdGUI()
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", raw, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ykvera:", err)
		os.Exit(1)
	}
}

// canonicalCommand maps the aliases to the primary command names, so the
// similar-looking "passwd" and "password" are spelled out as
// change-password and show-password.
func canonicalCommand(cmd string) string {
	switch cmd {
	case "passwd", "change":
		return "change-password"
	case "password", "display-password":
		return "show-password"
	case "umount", "dismount":
		return "unmount"
	case "ls":
		return "list"
	}
	return cmd
}

// ---- unlocking ----

type keyFlags struct {
	slot       int
	passphrase optionalValue
	pim        int
	// noYubiKey: the volume is unlocked with a typed VeraCrypt password
	// instead of the YubiKey (stock VeraCrypt volumes, recovery).
	noYubiKey bool
}

func (k *keyFlags) register(fs *flag.FlagSet) {
	fs.IntVar(&k.slot, "slot", 1, "YubiKey slot (1 or 2)")
	fs.Var(&k.passphrase, "passphrase", "add a passphrase as a second factor (prompted; -passphrase=VALUE to pass it directly)")
	fs.IntVar(&k.pim, "pim", 0, "VeraCrypt PIM")
}

// registerNoYubiKey adds -no-yubikey, for the commands that can open a volume
// with a plain VeraCrypt password.
func (k *keyFlags) registerNoYubiKey(fs *flag.FlagSet, usage string) {
	fs.BoolVar(&k.noYubiKey, "no-yubikey", false, usage)
}

// checkNoYubiKey rejects the YubiKey flags together with -no-yubikey.
func (k *keyFlags) checkNoYubiKey(fs *flag.FlagSet) error {
	if !k.noYubiKey {
		return nil
	}
	if k.passphrase.enabled() {
		return errors.New("-no-yubikey cannot be combined with -passphrase: type the whole VeraCrypt password instead")
	}
	if flagGiven(fs, "slot") {
		return errors.New("-no-yubikey cannot be combined with -slot")
	}
	return nil
}

func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

// weakPasswordSize is the length below which VeraCrypt warns about a password.
const weakPasswordSize = 20

// checkVeraPassword applies VeraCrypt's limits to a typed password.
func checkVeraPassword(pw []byte) error {
	if len(pw) == 0 {
		return errors.New("the VeraCrypt password is empty")
	}
	if len(pw) > vc.MaxPasswordSize {
		return fmt.Errorf("the VeraCrypt password is longer than %d bytes", vc.MaxPasswordSize)
	}
	return nil
}

// readVeraPassword asks for a plain VeraCrypt password (no YubiKey), twice if
// confirm is set.
func readVeraPassword(prompt string, confirm bool, read secretReader) ([]byte, error) {
	pw, err := read(prompt + ": ")
	if err != nil {
		return nil, err
	}
	if err := checkVeraPassword(pw); err != nil {
		clear(pw)
		return nil, err
	}
	if confirm {
		again, err := read("Repeat " + strings.ToLower(prompt[:1]) + prompt[1:] + ": ")
		if err != nil {
			clear(pw)
			return nil, err
		}
		match := string(again) == string(pw)
		clear(again)
		if !match {
			clear(pw)
			return nil, errors.New("passwords do not match")
		}
	}
	return pw, nil
}

// noYubiKeyHint explains a rejected plain password: the volume may need the key.
func noYubiKeyHint(err error) error {
	if errors.Is(err, vc.ErrBadHeader) {
		return fmt.Errorf("%w; it was tried as a plain VeraCrypt password: if the volume uses a YubiKey, unlock it with the YubiKey instead", err)
	}
	return err
}

// optionalValue is a flag that can be given bare or as -name=VALUE. The flag
// package calls Set("true") for a bare flag, so "true" and "" mean "no inline
// value" (prompt for the passphrase). -name=false disables the option, as a
// plain boolean flag did before.
type optionalValue struct {
	value string
	set   bool
}

// String never returns the passphrase itself, so it cannot leak through help
// or error messages.
func (o *optionalValue) String() string {
	if o.set {
		return "set"
	}
	return ""
}

func (o *optionalValue) Set(v string) error {
	o.value = v
	o.set = true
	return nil
}

// IsBoolFlag makes the flag package accept the option without a value.
func (o *optionalValue) IsBoolFlag() bool { return true }

// enabled reports whether the option was given and not explicitly disabled.
func (o *optionalValue) enabled() bool { return o.set && o.value != "false" }

// inline returns the value supplied as -name=VALUE. Bare and empty forms ask
// for the passphrase instead.
func (o *optionalValue) inline() (string, bool) {
	if o.enabled() && o.value != "" && o.value != "true" {
		return o.value, true
	}
	return "", false
}

type secretReader func(prompt string) ([]byte, error)

// challengeResponse is a variable so tests can use a simulated YubiKey.
var challengeResponse = yk.ChallengeResponse

// passwordFunc returns a vc.PasswordFunc that asks the YubiKey, using the
// header salt as the challenge. The passphrase (if any) is asked once.
func (k *keyFlags) passwordFunc(confirm bool) (vc.PasswordFunc, func(), error) {
	phrase, err := k.passphraseBytes(confirm, readSecret)
	if err != nil {
		return nil, nil, err
	}
	return k.passwordFuncWithPhrase(phrase), func() { clear(phrase) }, nil
}

// passwordFuncWithPhrase is like passwordFunc but uses an already-read
// passphrase. The caller keeps ownership of phrase and must clear it.
func (k *keyFlags) passwordFuncWithPhrase(phrase []byte) vc.PasswordFunc {
	return func(salt []byte) ([]byte, error) {
		resp, err := askYubiKey(k.slot, salt)
		if err != nil {
			return nil, err
		}
		pw := yk.Password(resp, phrase)
		clear(resp)
		return pw, nil
	}
}

func askYubiKey(slot int, salt []byte) ([]byte, error) {
	fmt.Fprintf(os.Stderr, "Asking YubiKey (slot %d)...\n", slot)
	return challengeResponse(slot, salt, func() {
		fmt.Fprintln(os.Stderr, "Touch your YubiKey.")
	})
}

// trueCryptNote is printed when a TrueCrypt volume is mounted.
const trueCryptNote = "note: this is a TrueCrypt volume; \"ykvera change-password -no-yubikey\" converts it to VeraCrypt (copy the file first)"

// updatedMessage is logged after the headers of a v1 volume were rewritten.
const updatedMessage = "Updated %s from password format v1 to v2.\n"

// unlocker produces the passwords of an existing volume. It asks the YubiKey
// once per header salt and keeps the responses, so the v1 password of ykvera
// 1.0.x (response + passphrase in clear) can be tried after the current one,
// and the volume updated to v2, without another touch.
type unlocker struct {
	slot   int
	phrase []byte // owned by the caller
	resps  map[string][]byte
	// Legacy is set by try when only the v1 password opened the volume.
	Legacy bool
}

func newUnlocker(slot int, phrase []byte) *unlocker {
	return &unlocker{slot: slot, phrase: phrase, resps: map[string][]byte{}}
}

func (u *unlocker) passwordFunc(legacy bool) vc.PasswordFunc {
	return func(salt []byte) ([]byte, error) {
		resp, ok := u.resps[string(salt)]
		if !ok {
			var err error
			if resp, err = askYubiKey(u.slot, salt); err != nil {
				return nil, err
			}
			u.resps[string(salt)] = resp
		}
		if legacy {
			return yk.LegacyPassword(resp, u.phrase), nil
		}
		return yk.Password(resp, u.phrase), nil
	}
}

// try runs op with the current password. If that is rejected and the volume
// has a passphrase, it runs op again with the v1 password and sets Legacy.
// Volumes without a passphrase have the same password in both formats.
func (u *unlocker) try(op func(vc.PasswordFunc) error) error {
	u.Legacy = false
	err := op(u.passwordFunc(false))
	if err == nil || len(u.phrase) == 0 || !errors.Is(err, vc.ErrBadHeader) {
		return err
	}
	if op(u.passwordFunc(true)) != nil {
		return err
	}
	u.Legacy = true
	return nil
}

// open unlocks path with try. It returns the volume and the VeraCrypt password
// that opened it, which the caller must clear.
func (u *unlocker) open(path string, pim int, readOnly bool) (*vc.Volume, []byte, error) {
	var vol *vc.Volume
	var pw []byte
	err := u.try(func(fn vc.PasswordFunc) error {
		var err error
		vol, err = vc.Open(path, pim, readOnly, capture(fn, &pw))
		return err
	})
	if err != nil {
		clear(pw)
		return nil, nil, err
	}
	return vol, pw, nil
}

// update rewrites the headers of a v1 volume that open has just unlocked with
// the v2 password. The salt stays, so the YubiKey response is the same and is
// not asked again.
func (u *unlocker) update(path string, pim int) error {
	if err := vc.ReencryptHeaders(path, pim, u.passwordFunc(true), u.passwordFunc(false)); err != nil {
		return err
	}
	u.Legacy = false
	return nil
}

// close forgets the YubiKey responses.
func (u *unlocker) close() {
	for _, r := range u.resps {
		clear(r)
	}
	clear(u.resps)
}

// passphraseBytes returns the passphrase configured by -passphrase. A bare
// -passphrase (or -passphrase=) prompts for it; an inline -passphrase=VALUE is
// used as-is without prompting, so scripts can avoid a terminal.
func (k *keyFlags) passphraseBytes(confirm bool, read secretReader) ([]byte, error) {
	if !k.passphrase.enabled() {
		return nil, nil
	}
	if v, ok := k.passphrase.inline(); ok {
		return []byte(v), nil
	}
	phrase, err := read("Passphrase: ")
	if err != nil {
		return nil, err
	}
	if confirm {
		again, err := read("Repeat passphrase: ")
		if err != nil {
			clear(phrase)
			return nil, err
		}
		if string(again) != string(phrase) {
			clear(phrase)
			clear(again)
			return nil, errors.New("passphrases do not match")
		}
		clear(again)
	}
	return phrase, nil
}

var readSecret secretReader = func(prompt string) ([]byte, error) {
	fmt.Fprint(os.Stderr, prompt)
	defer fmt.Fprintln(os.Stderr)
	return term.ReadPassword(int(os.Stdin.Fd()))
}

// readPasswordLine reads one password line from stdin, for adopting a volume
// that still uses a typed password. A trailing LF (and CR of a CRLF) is dropped.
func readPasswordLine() ([]byte, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if line == "" {
		return nil, errors.New("no password on standard input")
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	if len(line) > vc.MaxPasswordSize {
		return nil, fmt.Errorf("password from standard input is longer than %d bytes", vc.MaxPasswordSize)
	}
	return []byte(line), nil
}

// capture wraps a PasswordFunc and remembers the password that was produced,
// so it can be handed to a child process or reused without another touch.
func capture(fn vc.PasswordFunc, got *[]byte) vc.PasswordFunc {
	return func(salt []byte) ([]byte, error) {
		pw, err := fn(salt)
		if err == nil {
			clear(*got)
			*got = append([]byte(nil), pw...)
		}
		return pw, err
	}
}

func constant(pw []byte) vc.PasswordFunc {
	return func([]byte) ([]byte, error) { return append([]byte(nil), pw...), nil }
}

// ---- create ----

// createProgress, if set, receives volume creation progress (used by __gui).
var createProgress func(done, total int64)

func cmdCreate(args []string) error {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	var k keyFlags
	k.register(fs)
	size := fs.String("size", "", "volume file size, e.g. 500M, 20G (required)")
	cipherName := fs.String("cipher", "aes", "cipher: aes (hardware-accelerated), serpent or twofish")
	fsType := fs.String("fs", "exfat", "filesystem: exfat (default), hfs, apfs (APFS raw images need a partition map and may not mount)")
	label := fs.String("label", "YKVERA", "filesystem label")
	quick := fs.Bool("quick", false, "skip filling the volume with encrypted zeros (faster, reveals used space)")
	noFormat := fs.Bool("no-format", false, "create the encrypted container only, no filesystem")
	pos := parseInterspersed(fs, args)
	if len(pos) != 1 || *size == "" {
		fs.Usage()
		return errors.New("need -size and exactly one FILE")
	}
	n, err := parseSize(*size)
	if err != nil {
		return err
	}
	ciph, err := vc.ParseCipher(*cipherName)
	if err != nil {
		return err
	}
	path := pos[0]
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("refusing to overwrite existing file %q", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	fn, done, err := k.passwordFunc(true)
	if err != nil {
		return err
	}
	defer done()
	var pw []byte
	defer func() { clear(pw) }()

	lastPct := -1
	err = vc.Create(path, vc.CreateOptions{
		Size: n, PIM: k.pim, Quick: *quick, Cipher: ciph,
		Progress: func(d, t int64) {
			if createProgress != nil {
				createProgress(d, t)
			}
			if pct := int(d * 100 / t); pct != lastPct {
				lastPct = pct
				fmt.Fprintf(os.Stderr, "\rWriting encrypted volume: %3d%%", pct)
			}
		},
	}, capture(fn, &pw))
	if lastPct >= 0 {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Created %s (%s-XTS, SHA-512)\n", path, ciph)
	if *noFormat {
		return nil
	}

	vol, err := vc.Open(path, k.pim, false, constant(pw))
	if err != nil {
		return fmt.Errorf("reopen new volume: %w", err)
	}
	s, err := mount.Start(vol, mount.AttachOptions{NoMount: true})
	if err != nil {
		vol.Close()
		return fmt.Errorf("attach for formatting: %w (the encrypted container %s exists but has no filesystem)", err, path)
	}
	ferr := s.Format(*fsType, *label)
	if cerr := s.Close(false); cerr != nil && ferr == nil {
		ferr = cerr
	}
	if ferr != nil {
		return ferr
	}
	fmt.Fprintf(os.Stderr, "Formatted as %s. Mount with: ykvera mount %s\n", *fsType, path)
	return nil
}

// ---- mount ----

func cmdMount(args []string) error {
	_, err := mountVolume(args)
	return err
}

// mountVolume is the mount command. It reports whether the volume was updated
// from password format v1 to v2 on the way.
func mountVolume(args []string) (bool, error) {
	fs := flag.NewFlagSet("mount", flag.ExitOnError)
	var k keyFlags
	k.register(fs)
	k.registerNoYubiKey(fs, "unlock with a typed VeraCrypt password instead of the YubiKey (stock VeraCrypt volumes, recovery)")
	ro := fs.Bool("ro", false, "mount read-only")
	mp := fs.String("mountpoint", "", "mount point (default /Volumes/<label>)")
	fg := fs.Bool("f", false, "stay in the foreground (Ctrl-C unmounts)")
	pos := parseInterspersed(fs, args)
	if len(pos) != 1 {
		fs.Usage()
		return false, errors.New("need exactly one FILE")
	}
	if err := k.checkNoYubiKey(fs); err != nil {
		return false, err
	}
	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return false, err
	}
	if st, err := mount.Load(abs); err == nil && st.Alive() {
		return false, fmt.Errorf("%s is already mounted (%s)", abs, strings.Join(st.MountPoints, ", "))
	}

	vol, pw, updated, err := unlockForMount(abs, k, *ro)
	if err != nil {
		return false, err
	}
	defer clear(pw)
	if vol.UsedBackup {
		fmt.Fprintln(os.Stderr, "warning: primary header is damaged; opened with the backup header")
	}
	if vol.TrueCrypt() {
		fmt.Fprintln(os.Stderr, trueCryptNote)
	}

	if *fg {
		return updated, serve(vol, abs, *mp, func(st *mount.State, err error) {
			if err == nil {
				printMounted(st)
				fmt.Fprintln(os.Stderr, "Press Ctrl-C to unmount.")
			}
		})
	}
	vol.Close() // the background server reopens it with the same password
	return updated, spawnServer(abs, pw, k.pim, *ro, *mp)
}

// unlockForMount opens path for mounting and returns the volume and the
// password that opened it (the caller must clear it). A writable volume in
// password format v1 is updated to v2 first, without another touch. If the
// update fails, the volume is mounted as it is and updated at a later mount.
func unlockForMount(path string, k keyFlags, readOnly bool) (*vc.Volume, []byte, bool, error) {
	if k.noYubiKey {
		vol, pw, err := openWithPassword(path, k.pim, readOnly)
		return vol, pw, false, err
	}
	phrase, err := k.passphraseBytes(false, readSecret)
	if err != nil {
		return nil, nil, false, err
	}
	defer clear(phrase)
	u := newUnlocker(k.slot, phrase)
	defer u.close()

	vol, pw, err := u.open(path, k.pim, readOnly)
	if err != nil || !u.Legacy || readOnly {
		return vol, pw, false, err
	}
	vol.Close()
	clear(pw)
	updated := true
	if err := u.update(path, k.pim); err != nil {
		updated = false
		fmt.Fprintf(os.Stderr, "warning: could not update %s from password format v1 to v2: %v\n", path, err)
	} else {
		fmt.Fprintf(os.Stderr, updatedMessage, path)
	}
	vol, pw, err = u.open(path, k.pim, readOnly)
	if err != nil {
		return nil, nil, false, err
	}
	return vol, pw, updated, nil
}

// openWithPassword opens path with a typed VeraCrypt password. The YubiKey is
// never asked and the volume is never changed. It returns the password, which
// the caller must clear.
func openWithPassword(path string, pim int, readOnly bool) (*vc.Volume, []byte, error) {
	pw, err := readVeraPassword("VeraCrypt password", false, readSecret)
	if err != nil {
		return nil, nil, err
	}
	vol, err := vc.Open(path, pim, readOnly, constant(pw))
	if err != nil {
		clear(pw)
		return nil, nil, noYubiKeyHint(err)
	}
	return vol, pw, nil
}

func printMounted(st *mount.State) {
	if len(st.MountPoints) == 0 {
		fmt.Printf("Attached as %s (no mountable filesystem)\n", st.Dev)
		return
	}
	for _, m := range st.MountPoints {
		fmt.Printf("Mounted %s at %s (%s)\n", filepath.Base(st.Volume), m, st.Dev)
	}
}

// spawnServer starts a detached `ykvera __serve` that owns the FUSE mount.
// The password goes over a pipe (fd 3); the child reports readiness on fd 4.
func spawnServer(abs string, pw []byte, pim int, ro bool, mp string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	pwR, pwW, err := os.Pipe()
	if err != nil {
		return err
	}
	stR, stW, err := os.Pipe()
	if err != nil {
		return err
	}
	logPath := filepath.Join(os.TempDir(), fmt.Sprintf("ykvera-%d.log", os.Getuid()))
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()

	args := []string{"__serve", "-pim", strconv.Itoa(pim)}
	if ro {
		args = append(args, "-ro")
	}
	if mp != "" {
		args = append(args, "-mountpoint", mp)
	}
	args = append(args, abs)
	cmd := exec.Command(exe, args...)
	cmd.ExtraFiles = []*os.File{pwR, stW}
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	pwR.Close()
	stW.Close()
	_, werr := pwW.Write(pw)
	pwW.Close()
	if werr != nil {
		return werr
	}

	line, _ := bufio.NewReader(stR).ReadString('\n')
	stR.Close()
	line = strings.TrimSpace(line)
	if rest, ok := strings.CutPrefix(line, "ok "); ok {
		cmd.Process.Release()
		var st mount.State
		if err := json.Unmarshal([]byte(rest), &st); err != nil {
			return err
		}
		printMounted(&st)
		return nil
	}
	cmd.Wait()
	if msg, ok := strings.CutPrefix(line, "error "); ok {
		return errors.New(msg)
	}
	return fmt.Errorf("mount server exited without reporting; see %s", logPath)
}

// cmdServe is the background half of `mount`.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("__serve", flag.ExitOnError)
	pim := fs.Int("pim", 0, "")
	ro := fs.Bool("ro", false, "")
	mp := fs.String("mountpoint", "", "")
	pos := parseInterspersed(fs, args)
	status := os.NewFile(4, "status")
	report := func(st *mount.State, err error) {
		if status == nil {
			return
		}
		if err != nil {
			fmt.Fprintf(status, "error %s\n", strings.ReplaceAll(err.Error(), "\n", " "))
		} else {
			b, _ := json.Marshal(st)
			fmt.Fprintf(status, "ok %s\n", b)
		}
		status.Close()
		status = nil
	}
	if len(pos) != 1 {
		err := errors.New("__serve: need FILE")
		report(nil, err)
		return err
	}
	pw, err := io.ReadAll(os.NewFile(3, "password"))
	if err != nil {
		report(nil, err)
		return err
	}
	vol, err := vc.Open(pos[0], *pim, *ro, constant(pw))
	clear(pw)
	if err != nil {
		report(nil, err)
		return err
	}
	return serve(vol, pos[0], *mp, report)
}

// serve attaches vol, records state, and blocks until a signal or until the
// disk is ejected elsewhere (Finder, diskutil), then tears down cleanly.
func serve(vol *vc.Volume, abs, mp string, ready func(*mount.State, error)) error {
	s, err := mount.Start(vol, mount.AttachOptions{MountPoint: mp})
	if err != nil {
		vol.Close()
		ready(nil, err)
		return err
	}
	st := &mount.State{
		Volume: abs, PID: os.Getpid(), Dev: s.Dev,
		MountPoints: s.MountPoints(), FuseDir: s.FuseDir(), ReadOnly: vol.ReadOnly(),
	}
	if err := st.Save(); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not save mount state:", err)
	}
	defer st.Remove()
	ready(st, nil)

	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case sig := <-s.Signals():
			fmt.Fprintf(os.Stderr, "%s: %v, unmounting\n", abs, sig)
		case <-tick.C:
			if s.Attached() {
				continue
			}
			fmt.Fprintf(os.Stderr, "%s: disk was ejected, shutting down\n", abs)
		}
		if err := s.Close(false); err != nil {
			if s.Attached() {
				// Busy: keep serving rather than yanking the disk from under the user.
				fmt.Fprintln(os.Stderr, "unmount failed, volume stays mounted:", err)
				continue
			}
			return err
		}
		return nil
	}
}

// ---- unmount / list / show-password ----

func cmdUnmount(args []string) error {
	fs := flag.NewFlagSet("unmount", flag.ExitOnError)
	force := fs.Bool("force", false, "force detach even if files are open")
	pos := parseInterspersed(fs, args)
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one FILE, mount point or device")
	}
	st, err := mount.Find(pos[0])
	if err != nil {
		return err
	}
	// Detach here so a "resource busy" error reaches the user directly.
	if _, err := os.Stat(st.Dev); err == nil {
		if err := mount.Detach(st.Dev, *force); err != nil {
			return err
		}
	}
	if err := syscall.Kill(st.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		if !st.Alive() {
			fmt.Printf("Unmounted %s\n", st.Volume)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("server (pid %d) did not exit; the disk is detached", st.PID)
}

func cmdList() error {
	all, err := mount.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Println("No ykvera volumes mounted.")
		return nil
	}
	for _, st := range all {
		ro := ""
		if st.ReadOnly {
			ro = " (read-only)"
		}
		fmt.Printf("%s\t%s\t%s%s\n", st.Volume, st.Dev, strings.Join(st.MountPoints, ","), ro)
	}
	return nil
}

func cmdPassword(args []string) error {
	fs := flag.NewFlagSet("show-password", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: ykvera show-password [flags] FILE")
		fmt.Fprintln(fs.Output(), "Print the password that stock VeraCrypt accepts. Requires an interactive terminal and a typed REVEAL confirmation.")
		fs.PrintDefaults()
	}
	var k keyFlags
	k.register(fs)
	pos := parseInterspersed(fs, args)
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("need exactly one FILE")
	}
	if err := requireInteractiveTerminal(); err != nil {
		return err
	}
	if err := confirmReveal(os.Stdin, os.Stderr, pos[0]); err != nil {
		return err
	}
	pw, err := volumePassword(pos[0], k)
	if err != nil {
		return err
	}
	defer clear(pw)
	fmt.Fprintln(os.Stderr, "VeraCrypt password for this volume (anyone with it can open the volume):")
	fmt.Println(string(pw))
	fmt.Fprintln(os.Stderr, "Clear the terminal scrollback when you are done.")
	return nil
}

// requireInteractiveTerminal keeps the recovery password out of pipes, files
// and scripts. show-password is a break-glass command, not an automation API.
func requireInteractiveTerminal() error {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("show-password needs an interactive terminal: run it directly in Terminal")
	}
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("show-password refuses to write the password to a pipe or file: run it directly in Terminal")
	}
	return nil
}

// confirmReveal requires an explicit typed confirmation before the YubiKey is
// touched. It is separate from cmdPassword so the warning and the exact
// accepted answer are testable.
func confirmReveal(r io.Reader, w io.Writer, path string) error {
	fmt.Fprintf(w, "WARNING: this prints the VeraCrypt password for:\n  %s\n\n"+
		"Anyone who sees it can open the volume without the YubiKey.\n"+
		"It will be shown on this terminal and may remain in the scrollback.\n\n"+
		"Type REVEAL to continue, or anything else to cancel: ", path)
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimSpace(line) != "REVEAL" {
		return errors.New("cancelled: the password was not shown")
	}
	return nil
}

// volumePassword opens the volume read-only and returns the password that
// unlocked it. The caller owns and must clear the result. A v1 password
// contains the passphrase in clear and is never returned: a v1 volume is
// updated to v2 first, and the v2 password is returned.
func volumePassword(path string, k keyFlags) ([]byte, error) {
	phrase, err := k.passphraseBytes(false, readSecret)
	if err != nil {
		return nil, err
	}
	defer clear(phrase)
	u := newUnlocker(k.slot, phrase)
	defer u.close()

	vol, pw, err := u.open(path, k.pim, true)
	if err != nil {
		return nil, err
	}
	vol.Close()
	if !u.Legacy {
		return pw, nil
	}
	clear(pw)
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if st, err := mount.Load(abs); err == nil && st.Alive() {
		return nil, fmt.Errorf("%s needs a quick update before its password can be shown: unmount it and run show-password again", path)
	}
	if err := u.update(abs, k.pim); err != nil {
		return nil, fmt.Errorf("cannot show the password: updating %s from password format v1 to v2 failed: %w", path, err)
	}
	fmt.Fprintf(os.Stderr, updatedMessage, path)
	vol, pw, err = u.open(abs, k.pim, true)
	if err != nil {
		return nil, err
	}
	vol.Close()
	return pw, nil
}

// openVolume unlocks path with the YubiKey and the -passphrase of k, trying
// password format v1 if v2 fails. It returns the volume, the VeraCrypt
// password that opened it (the caller must clear it) and whether that was v1.
// It never changes the volume.
func openVolume(path string, k keyFlags, readOnly bool) (*vc.Volume, []byte, bool, error) {
	phrase, err := k.passphraseBytes(false, readSecret)
	if err != nil {
		return nil, nil, false, err
	}
	defer clear(phrase)
	u := newUnlocker(k.slot, phrase)
	defer u.close()
	vol, pw, err := u.open(path, k.pim, readOnly)
	if err != nil {
		return nil, nil, false, err
	}
	return vol, pw, u.Legacy, nil
}

// ---- change-password ----

func cmdPasswd(args []string) error {
	_, err := changePassword(args)
	return err
}

// changePassword is the change-password command. It reports whether the
// volume was in password format v1; the new headers are always v2.
func changePassword(args []string) (bool, error) {
	fs := flag.NewFlagSet("change-password", flag.ExitOnError)
	var k keyFlags
	k.register(fs)
	fs.Lookup("passphrase").Usage = "current volume passphrase (prompted; kept unless -new-passphrase/-no-new-passphrase)"
	newPassphrase := fs.Bool("new-passphrase", false, "set a new passphrase (prompted twice)")
	noNewPassphrase := fs.Bool("no-new-passphrase", false, "remove the current passphrase")
	newPIMFlag := fs.Int("new-pim", 0, "new PIM (default: keep the current one)")
	k.registerNoYubiKey(fs, "the current password is a typed VeraCrypt password, not the YubiKey (prompted; adopt an existing volume)")
	oldStdin := fs.Bool("old-password-stdin", false, "like -no-yubikey, but read the current password from stdin")
	newNoYubiKey := fs.Bool("new-no-yubikey", false, "set a typed VeraCrypt password instead of the YubiKey (prompted twice); the volume will no longer need the key")
	pos := parseInterspersed(fs, args)
	if len(pos) != 1 {
		fs.Usage()
		return false, errors.New("need exactly one FILE")
	}
	if *newPassphrase && *noNewPassphrase {
		return false, errors.New("-new-passphrase and -no-new-passphrase are mutually exclusive")
	}
	if *oldStdin && k.passphrase.enabled() {
		return false, errors.New("-old-password-stdin cannot be combined with -passphrase")
	}
	if *oldStdin && k.noYubiKey {
		return false, errors.New("-old-password-stdin and -no-yubikey are mutually exclusive")
	}
	if k.noYubiKey && k.passphrase.enabled() {
		return false, errors.New("-no-yubikey cannot be combined with -passphrase: type the whole VeraCrypt password instead")
	}
	if *newNoYubiKey && (*newPassphrase || *noNewPassphrase) {
		return false, errors.New("-new-no-yubikey cannot be combined with -new-passphrase or -no-new-passphrase")
	}
	if k.pim < 0 || k.pim > vc.MaxPIM {
		return false, fmt.Errorf("PIM must be between 0 and %d", vc.MaxPIM)
	}
	np := k.pim
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "new-pim" {
			np = *newPIMFlag
		}
	})
	if np < 0 || np > vc.MaxPIM {
		return false, fmt.Errorf("new PIM must be between 0 and %d", vc.MaxPIM)
	}

	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return false, err
	}
	if st, err := mount.Load(abs); err == nil && st.Alive() {
		return false, fmt.Errorf("%s is mounted; unmount it first", abs)
	}

	// rekey runs vc.Rekey with the current password. With the YubiKey it falls
	// back to password format v1, so a v1 volume also ends up in v2.
	var rekey func(newFn vc.PasswordFunc) error
	var u *unlocker
	var oldPhrase []byte
	oldDone := func() {}
	oldPlain := *oldStdin || k.noYubiKey
	if oldPlain {
		var pw []byte
		if *oldStdin {
			pw, err = readPasswordLine()
		} else {
			pw, err = readVeraPassword("Current VeraCrypt password", false, readSecret)
		}
		if err != nil {
			return false, err
		}
		oldDone = func() { clear(pw) }
		rekey = func(newFn vc.PasswordFunc) error {
			return noYubiKeyHint(vc.Rekey(abs, k.pim, constant(pw), np, newFn))
		}
	} else {
		// Read the current passphrase once. Unless -new-passphrase or
		// -no-new-passphrase says otherwise, the new password keeps it.
		if k.passphrase.enabled() {
			oldPhrase, err = k.passphraseBytes(false, readSecret)
			if err != nil {
				return false, err
			}
			oldDone = func() { clear(oldPhrase) }
		}
		u = newUnlocker(k.slot, oldPhrase)
		rekey = func(newFn vc.PasswordFunc) error {
			return u.try(func(oldFn vc.PasswordFunc) error {
				return vc.Rekey(abs, k.pim, oldFn, np, newFn)
			})
		}
	}
	defer oldDone()
	if u != nil {
		defer u.close()
	}

	nk := keyFlags{slot: k.slot, pim: np}
	var newFn vc.PasswordFunc
	newDone := func() {}
	switch {
	case *newNoYubiKey:
		pw, err := readVeraPassword("New VeraCrypt password", true, readSecret)
		if err != nil {
			return false, err
		}
		if len(pw) < weakPasswordSize {
			fmt.Fprintf(os.Stderr, "warning: the new password is shorter than %d characters; VeraCrypt considers such passwords weak\n", weakPasswordSize)
		}
		newFn, newDone = constant(pw), func() { clear(pw) }
	case *newPassphrase:
		nk.passphrase = optionalValue{value: "true", set: true}
		newFn, newDone, err = nk.passwordFunc(true)
		if err != nil {
			return false, err
		}
	case *noNewPassphrase:
		newFn = nk.passwordFuncWithPhrase(nil)
	default:
		// Keep the current passphrase; oldPhrase is nil when there is none.
		newFn = nk.passwordFuncWithPhrase(oldPhrase)
	}
	defer newDone()

	if err := rekey(newFn); err != nil {
		return false, err
	}
	updated := u != nil && u.Legacy
	if updated {
		fmt.Fprintf(os.Stderr, updatedMessage, abs)
	}
	fmt.Fprintln(os.Stderr, "Password changed: new salt generated, data untouched.")
	switch {
	case *newNoYubiKey && !oldPlain:
		fmt.Fprintln(os.Stderr, "The volume no longer needs the YubiKey: the VeraCrypt password alone opens it.")
	case !*newNoYubiKey && oldPlain:
		fmt.Fprintln(os.Stderr, "The volume now needs the YubiKey; the old password no longer opens it.")
	}
	return updated, nil
}

// ---- helpers ----

// parseInterspersed lets flags appear before or after positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func parseSize(s string) (int64, error) {
	mult := int64(1)
	u := strings.ToUpper(strings.TrimSpace(s))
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
		return 0, fmt.Errorf("bad size %q", s)
	}
	return n * mult, nil
}

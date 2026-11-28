# ykvera

A command-line tool for macOS that creates and mounts **VeraCrypt volumes unlocked by a
YubiKey** (HMAC-SHA1 challenge-response) instead of a typed password.

The volumes are ordinary VeraCrypt volumes, so stock VeraCrypt can always open them
(see [Recovery](#recovery)).

## Scope

| Supported | Not supported |
|---|---|
| File-hosted volumes; adopting existing VeraCrypt volumes (AES/Serpent/Twofish + SHA-512) | Partitions and devices, system encryption, in-place encryption of existing plaintext data |
| AES-256-XTS, Serpent-256-XTS or Twofish-256-XTS, with PBKDF2-HMAC-SHA512 | Camellia, Kuznyechik, cascades, other hashes, Argon2 |
| Normal volumes with an optional PIM | Hidden volumes, keyfiles, TrueCrypt mode |
| macOS | Linux, for now |

### Existing data

ykvera does **not** encrypt an existing plaintext file, partition, or disk in
place: create a volume and copy the data into it.

It can, however, take over an existing VeraCrypt volume within the supported
cipher/KDF subset without touching the data: `ykvera change-password -old-password-stdin`
re-encrypts only the two headers with a new salt and the YubiKey-derived
password (see [Adopting an existing volume](#adopting-an-existing-volume)).

`ykvera mount` itself never prompts for a typed password; after adoption the
volume is unlocked by the YubiKey like any other ykvera volume.

## How it works

```
salt (first 64 bytes of the volume, unencrypted)
   │  YubiKey HMAC-SHA1, slot 1
   ▼
20-byte response ──hex──► "3f9a…c1" (+ optional passphrase) = VeraCrypt password
   │  PBKDF2-SHA512 (500k iterations, or by PIM)
   ▼
header key ──► decrypt header ──► master key ──► AES-XTS sectors
                                                   │
FUSE (FUSE-T or macFUSE): private dir/volume.img ◄─┘  (decrypted, raw)
   │  hdiutil attach -imagekey diskimage-class=CRawDiskImage
   ▼
/dev/diskN ──► /Volumes/<label>
```

- **The challenge is the volume's own salt.** Every volume gets a different password, and
  you don't have to keep any extra file next to it. `create` writes the backup header
  with the same salt, so the same YubiKey response also opens the backup header.
- **Mounting works the way VeraCrypt does it on macOS:** a FUSE filesystem serves the
  decrypted image and `hdiutil` attaches it as a raw disk. ykvera waits for the image
  to appear before attaching it: FUSE-T's mount is asynchronous, and attaching too
  early makes `hdiutil` fail with "file or directory does not exist".
- `mount` returns once the volume is mounted. A detached `ykvera __serve` process keeps
  serving FUSE until you run `ykvera unmount` or eject the disk in Finder.
- `unmount` runs `hdiutil detach` first and stops FUSE afterwards. If the volume is busy,
  you get the error and the volume stays mounted; it is never pulled out from under
  open files.

## Requirements

- macOS with Xcode Command Line Tools (`xcode-select --install`). cgo needs clang.
- Go 1.27.1 or newer.
- **FUSE-T** (https://www.fuse-t.org) or **macFUSE**. FUSE-T needs no kernel
  extension. cgofuse loads macFUSE if both are installed. FUSE-T defaults to its NFS
  backend; macOS may ask for access to network volumes the first time, allow it. Use
  `YKVERA_FUSE_OPTS="-o backend=smb"` to select FUSE-T's SMB backend instead (it needs
  Local Network permission).
- A YubiKey with the OTP application enabled and a slot set up for HMAC-SHA1.

hidapi is bundled through `github.com/sstallion/go-hid`, so there is nothing to install
from Homebrew.

### Permissions on macOS

macOS grants these permissions **per user account** (and per terminal app), so an
account where ykvera works does not authorize another account:

- **Input Monitoring**: needed to talk to the YubiKey over HID. System Settings →
  Privacy & Security → Input Monitoring → enable your terminal.
- **Network Volumes**: needed by FUSE-T, which exposes the decrypted image as an NFS
  volume. System Settings → Privacy & Security → Files and Folders → your terminal →
  enable "Network Volumes". Without it, `hdiutil` fails with "operation not permitted"
  or "file or directory does not exist".
- **Local Network**: only if you switch FUSE-T to its SMB backend with
  `YKVERA_FUSE_OPTS="-o backend=smb"`.

Restart the terminal after changing these permissions. When macOS denies access, ykvera
prints these steps alongside the underlying error.

## Build

```sh
go build -ldflags="-s -w" -o ykvera ./cmd/ykvera
go test ./...
```

`-s -w` strips the symbol table and DWARF debug info from the release binary.

Or let the Python helper check the toolchain, download modules, build, vet and test:

```sh
python3 scripts/build.py
python3 scripts/build.py --bench    # also run the benchmark
python3 scripts/build.py --help
```

## macOS app

A superminimal SwiftUI frontend lives in `gui/`. It bundles the Go helper, owns
the YubiKey HID interface (so macOS grants Input Monitoring to the app, not the
terminal) and speaks the hidden `ykvera __gui` JSON protocol. The main window is
a dashboard; Create, Mount, Show password and Change password open sheets with
progress and close on success. Slot 1 is the default. Build it with:

```sh
python3 scripts/build-app.py
open dist/ykVera.app
```

See `gui/README.md` for permissions, the self-signed certificate setup, the JSON
protocol and the HID harness. Run `scripts/make-signing-cert.sh` once so rebuilds
keep the same signing identity and macOS does not ask for permissions again.

## YubiKey setup

```sh
# Generate a random HMAC-SHA1 secret in slot 1. Add --touch to require a tap.
ykman otp chalresp --generate 1
```

**Make a backup key.** If the only key is lost, the volume is gone. Program the same
secret into two keys:

```sh
SECRET=$(openssl rand -hex 20)
ykman otp chalresp 1 "$SECRET"        # key 1
ykman otp chalresp 1 "$SECRET"        # key 2 (swap keys and run again)
unset SECRET                          # or write it down and store it offline
```

Use the same tool and the same options on both keys. Fixed-64 and variable-length slot
modes give different responses for the same challenge.

## Usage

```sh
ykvera create -size 20G -fs exfat -label Vault ~/vault.hc  # touch the key when asked
ykvera mount ~/vault.hc                                    # → /Volumes/Vault
ykvera show-password ~/vault.hc                            # print the recovery password
ykvera change-password ~/vault.hc                          # change passphrase/PIM, rotate the salt
ykvera list
ykvera unmount ~/vault.hc                                  # or /Volumes/Vault, or /dev/diskN
```

The short names `passwd` and `password` still work as aliases for
`change-password` and `show-password`; `display-password` is also accepted.

Flags shared by `create`, `mount`, `change-password` and `show-password`:

- `-slot 1|2`
- `-passphrase[=VALUE]`: append a passphrase to the response. This gives two factors.
  With no value (or `-passphrase=`), ykvera prompts for it. `-passphrase=VALUE` skips
  the prompt for non-interactive use, but the value is visible in the process list and
  shell history, so prefer the prompt when a terminal is available.
- `-pim N`

`create` flags:

- `-cipher aes|serpent|twofish` (default `aes`). AES uses the CPU's AES instructions and is
  much faster. Serpent and Twofish run in software; pick them only if you specifically want
  a non-AES cipher or need to open an existing volume. `mount` detects the cipher by itself,
  as VeraCrypt does. Run `ykvera bench` to compare their speed on your machine.
- `-fs exfat|hfs|apfs` (default `exfat`). exFAT is also readable by VeraCrypt on
  Windows/Linux. APFS is kept for experimentation, but a bare APFS container on a raw
  image does not mount via hdiutil; use exFAT or HFS+ for a mountable volume.
- `-quick`: skip the encrypted-zero fill.
- `-no-format`: create the encrypted container only.

`mount` flags:

- `-ro`: read-only.
- `-mountpoint DIR`
- `-f`: stay in the foreground; Ctrl-C unmounts.

The background server logs to `$TMPDIR/ykvera-<uid>.log`.

`change-password` flags:

- `-passphrase`: the current volume has a passphrase; ykvera prompts for it. The new
  password keeps that passphrase unless you pass one of the next two flags.
- `-new-passphrase`: set a new passphrase (prompted twice).
- `-no-new-passphrase`: remove the current passphrase.
- `-new-pim N`: new PIM (default: keep the current one).
- `-old-password-stdin`: read the current password from stdin instead of the
  YubiKey. This is how you adopt an existing VeraCrypt volume.

## Changing the password

`ykvera change-password ~/vault.hc` changes the password without re-encrypting the data:
it generates a fresh salt, derives the new password from the YubiKey (plus the
new passphrase, if any) and rewrites the primary and backup headers. The master
key and the encrypted data are untouched, so the operation is fast.

Use it instead of changing the password with stock VeraCrypt. VeraCrypt always
generates its own random salt when it changes a password, and ykvera's password
is derived from the salt, so a password change made by stock VeraCrypt would
make the volume unreadable by ykvera.

To move a volume to a different YubiKey (a different HMAC secret):

1. Run `ykvera show-password vol.hc` with the old key and copy the printed password.
2. Program the new key.
3. With the new key connected, run
   `printf '%s\n' "$OLD_PASSWORD" | ykvera change-password -old-password-stdin vol.hc`.

If the current volume uses a passphrase, `change-password -passphrase` keeps it by
default: the passphrase is asked once and reused for the new password. Pass
`-new-passphrase` to replace it, or `-no-new-passphrase` to remove it. The volume must
be unmounted.

## Adopting an existing volume

`ykvera change-password -old-password-stdin` also adopts a volume created by stock
VeraCrypt, within the supported cipher/KDF subset (AES/Serpent/Twofish + SHA-512). The
data is not touched: only the headers are re-encrypted with a new salt and the
YubiKey-derived password.

```sh
printf '%s\n' "$CURRENT_PASSWORD" | ykvera change-password -old-password-stdin ~/old.hc
```

From then on `ykvera mount ~/old.hc` unlocks it with the YubiKey. If the volume
uses an unsupported cipher or KDF, adoption fails; extend `internal/vc` or use
stock VeraCrypt's CLI.

## Benchmark

```sh
ykvera bench
```

`bench` measures sector-encryption speed on one core, cipher only, for:

- the ciphers ykvera actually uses: AES-XTS, Serpent-XTS and Twofish-XTS through
  `go-encryptions/xts` (fused ARM64/AMD64 kernel, portable fallback elsewhere);
- **AES-XTS through Apple CommonCrypto** (macOS only). It first runs a self-test that
  checks the output is byte-identical to the VeraCrypt-compatible Go XTS. Run
  `go test ./internal/ccxts` for the same check.

On an Apple M3, one core, 512-byte sectors: AES-XTS ~8.0 GB/s, Serpent-XTS ~270 MB/s,
Twofish-XTS ~120 MB/s, Apple CommonCrypto AES-XTS ~3.6 GB/s. Numbers depend on the
machine; on architectures without the fused XTS kernel, `go-encryptions/xts` falls back
to the portable per-block path.

## Recovery

```sh
ykvera show-password ~/vault.hc     # prints the 40-hex-character password (+ passphrase)
```

Type that password (and the PIM, if you set one) into stock VeraCrypt to open the volume
without ykvera. You still need the YubiKey to compute it, unless you saved the password
or the HMAC secret offline. If you change the password with stock VeraCrypt, ykvera stops
working for that volume because VeraCrypt picks its own salt; use `ykvera change-password`
instead.

## Tested vs. not yet tested

Tested on Linux by `go test ./...`:

- Opening a real VeraCrypt-made SHA-512/AES volume from cryptsetup's test suite,
  and decrypting a real TrueCrypt-made Twofish-XTS volume (same sector format)
  (`internal/vc/testdata`).
- Wrong password and wrong PIM.
- Create, reopen, unaligned writes, and fallback to the backup header.
- Rekey: changing password/PIM, rotating the salt, repairing a damaged primary header,
  and adopting a volume that still uses a typed password.
- The YubiKey HID frame and response protocol, against a simulated key (including the
  touch-wait path).
- hdiutil plist parsing.

The darwin-only code (`hid_darwin.go`, `session_darwin.go`) type-checks against the real
cgofuse and go-hid APIs, but **has not run on a Mac yet**. Things to check first:

1. **YubiKey on macOS.** It may ask for *Input Monitoring* permission for the terminal,
   because the OTP interface is a HID keyboard.
2. **FUSE plus hdiutil as a normal user.** VeraCrypt adds `allow_other` only when running
   as root. Extra FUSE options can be passed with `YKVERA_FUSE_OPTS="-o foo"`.
3. **APFS on the raw attached disk.** A bare APFS container does not mount through
   `hdiutil` in this setup; use `-fs exfat` or `-fs hfs`. A real APFS volume would need
   a GPT partition map inside the VeraCrypt container.

## Layout

```
cmd/ykvera            CLI (create, mount, unmount, list, change-password, show-password, internal __serve)
internal/vc           VeraCrypt header format, PBKDF2, AES/Serpent/Twofish XTS sector I/O, creation, rekey
internal/yk           YubiKey OTP HMAC-SHA1 challenge-response (macOS HID transport)
internal/mount        FUSE image filesystem + hdiutil (macOS), mount state files
internal/ccxts        AES-XTS via Apple CommonCrypto (benchmark + self-test only, for now)
```

Linux later: implement `internal/yk` over hidraw, and in place of FUSE either map the
volume with dm-crypt through libcryptsetup or reuse cgofuse plus a loop device.

## License

ykvera is licensed under the Apache License, Version 2.0. See `LICENSE` and
`NOTICE`.

Third-party components, the VeraCrypt/TrueCrypt attribution for the macOS FUSE
option values, and the GPL-2.0 test fixtures are documented in
`THIRD_PARTY_NOTICES.md` (full texts in `LICENSES/`).

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykvera is
not affiliated with, endorsed by, or sponsored by IDRIX, AM Crypto, or the
VeraCrypt or TrueCrypt projects. "VeraCrypt" is used only to describe format
compatibility.

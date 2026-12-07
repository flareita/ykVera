# ykvera

ykvera creates and mounts VeraCrypt volumes that are unlocked with a YubiKey (HMAC-SHA1 challenge-response) instead of a typed password.

The volumes are ordinary VeraCrypt volumes. Program two YubiKeys with the same secret: either key opens them, so a lost or broken key costs nothing (see [YubiKey setup](#yubikey-setup)). Stock VeraCrypt and TrueCrypt volumes can also be opened with their password, without a YubiKey (see [Opening a volume without the YubiKey](#opening-a-volume-without-the-yubikey)). ykvera runs on macOS. For daily use, the companion app `ykVera.app` is the easiest way in (see [The macOS app](#the-macos-app)).

## Scope

| Supported | Not supported |
|---|---|
| File-hosted volumes, including adopting existing VeraCrypt volumes | Partitions and devices, system encryption, encrypting existing plaintext in place |
| AES, Serpent or Twofish in XTS mode, PBKDF2-HMAC-SHA512 | Other ciphers and cascades, other hashes, Argon2 |
| Normal volumes with an optional PIM | Hidden volumes, keyfiles |
| TrueCrypt 6.0+ volumes with RIPEMD-160 or SHA-512, opened or converted (see [TrueCrypt volumes](#truecrypt-volumes)) | TrueCrypt Whirlpool, TrueCrypt before 6.0 |
| macOS | Linux (not implemented yet) |

ykvera does not encrypt existing files in place: create a volume and copy the data into it. It can also adopt an existing VeraCrypt volume, only its headers are re-encrypted (see [Adopting an existing volume](#adopting-an-existing-volume)).

## How it works

```
salt (first 64 bytes of the volume, unencrypted)
   │  YubiKey HMAC-SHA1, slot 1
   ▼
20-byte response
   │  no passphrase:   hex(response), 40 characters
   │  with passphrase: hex(PBKDF2-SHA512(passphrase, "ykvera-v2" || response, 500k)), 64 characters
   ▼
VeraCrypt password
   │  PBKDF2-SHA512 (500k iterations, or by PIM), as in stock VeraCrypt
   ▼
header key ──► decrypt header ──► master key ──► AES-XTS sectors
                                                   │
FUSE-T (bundled, static): private dir/volume.img ◄─┘  (decrypted, raw)
   │  hdiutil attach -imagekey diskimage-class=CRawDiskImage
   ▼
/dev/diskN ──► /Volumes/<label>
```

* The challenge is the volume's own salt, so each volume has its own password and no extra file is needed. `create` writes the backup header with the same salt, so the same YubiKey response opens either header.
* `mount` returns once the volume is mounted. A detached `ykvera __serve` process keeps serving the decrypted image until you run `ykvera unmount` or eject the disk.
* `unmount` detaches the disk first. If the volume is busy, it stays mounted and you get an error.

## Requirements

To run ykvera, the CLI or the app:

* macOS.
* **FUSE-T** is bundled with ykvera: it is linked statically and its mount program is installed under `~/.fuse-t` on first use, so there is nothing to install separately and no macFUSE kernel extension. `change-password`, `list`, `bench` and `create -no-format` work without mounting. FUSE-T's default NFS backend may ask for access to network volumes, `YKVERA_FUSE_OPTS="-o backend=smb"` selects the SMB backend instead.
* A YubiKey with the OTP application enabled and an HMAC-SHA1 secret in slot 1 or 2. Program a second key with the same secret: it is the backup ([YubiKey setup](#yubikey-setup)). Mounting with a VeraCrypt password (`-no-yubikey`) needs no key.

To build from source you also need:

* Xcode Command Line Tools (`xcode-select --install`). cgo needs clang.
* Go 1.27.1 or newer.
* The FUSE-T 1.2.9 files in `third_party/fuse-t` (static library, headers and `go-nfsv4`). They are not tracked by git, see [Bundled FUSE-T](#bundled-fuse-t).

hidapi is bundled through `github.com/sstallion/go-hid`, so there is nothing to install from Homebrew.

### Permissions on macOS

macOS grants these per user account and separately to each app:

* **Input Monitoring**: needed to talk to the YubiKey over HID. Grant it to `ykVera.app`; the app asks for it the first time an action uses the YubiKey. Mounting with a VeraCrypt password (`-no-yubikey`) does not need it. The CLI-only command that prints the password for stock VeraCrypt needs it on the terminal instead: grant it to the terminal only while you use that command. Programs started from that terminal inherit it, including the ability to read the keyboard.
* **Files and Folders → Network Volumes**: needed by FUSE-T's NFS backend. Without it, `hdiutil` fails with "operation not permitted".
* **Local Network**: only with the SMB backend.

Restart the app or the terminal after changing these.

## Build from source

```sh
go generate ./internal/mount   # stage third_party/fuse-t/bin/go-nfsv4
go build -ldflags="-s -w" -o ykvera ./cmd/ykvera
go test ./...
```

Or let the build script check the toolchain, download modules, build, vet and test:

```sh
python3 scripts/build.py              # --bench also runs the benchmark, --help lists the options
```

## The macOS app

`ykVera.app` owns the YubiKey HID interface, so Input Monitoring is granted to the app rather than to a terminal. Everything else is done by the bundled Go helper, `ykvera-helper`. FUSE-T is bundled with the helper (see [Requirements](#requirements)).

```sh
python3 scripts/build-app.py          # builds dist/ykVera.app
bash scripts/build-dmg.sh             # builds dist/ykVera-<version>.dmg
open dist/ykVera.app
```

The DMG contains `ykVera.app` and an `Applications` link: open it, then drag the app to Applications. Build and sign the app first, the DMG copies that exact bundle.

Drag a `.hc`, `.tc` or `.vc` volume onto the open window, or choose ykVera in Finder's **Open With**, to open the Mount sheet with the path already filled.

Without a maintainer keychain, the build signs the app ad-hoc. That needs no keychain and no password, but:

* The first time you use the YubiKey, macOS asks for Input Monitoring, and for Network Volumes when you create or mount a volume. Grant both in System Settings → Privacy & Security, then restart the app.
* Every rebuild changes the signature, so macOS asks for both permissions again.

See [gui/README.md](gui/README.md) for the interface and the protocol. Maintainers who want the permissions to survive rebuilds read [For maintainers](#for-maintainers).

## For maintainers

### Bundled FUSE-T

ykvera does not load FUSE-T from `/usr/local/lib`. The cgofuse fork in
`third_party/cgofuse` links `libfuse-t.a` statically, and `internal/mount`
embeds FUSE-T's `go-nfsv4` mount program and writes it to
`~/.fuse-t/usr/local/bin/go-nfsv4` before the first mount. The app bundle
therefore needs no FUSE-T installation and no macFUSE kernel extension.

`third_party/fuse-t` is not tracked by git because `go-nfsv4` is about 20 MB.
Populate it from the official FUSE-T 1.2.9 installer:

```sh
bash scripts/vendor-fuse-t.sh
```

The script uses the Homebrew cache when the cask was installed, otherwise it
downloads the pinned installer and checks its SHA-256. It copies the static
library, the `fuse` and `fuse3` headers, `go-nfsv4` and the license into
`third_party/fuse-t`. The build scripts (`scripts/fuset.py`) stage
`go-nfsv4` into `internal/mount/bin` for `go:embed` and stop with this
instruction when the files are missing.

FUSE-T is free for non-commercial use, commercial use or bundling with
commercial software needs a commercial license from the FUSE-T authors. The
bundled libfuse is LGPL-2.1. Read `THIRD_PARTY_NOTICES.md` before distributing
binaries.

### Stable signing identity

A stable identity keeps the macOS permissions across rebuilds. Create it once on your Mac:

```sh
bash scripts/make-signing-cert.sh
```

* The script creates a self-signed "ykVera Self Signed" identity in `~/Library/Keychains/ykvera-signing.keychain-db`. You choose the keychain password in a dialog. It is stored nowhere else, so keep it in a password manager.
* The script does nothing if that keychain already exists. A new certificate changes the designated requirement, and macOS forgets the permissions.
* When the keychain exists, `build-app.py` uses the identity and stops if it is missing. `--identity -` signs ad-hoc on purpose.
* The first build asks macOS whether `codesign` may use the key. Choose **Always Allow**, not **Allow**. The helper and the app are signed in one `codesign` call, so the key is requested once, the two "replacing existing signature" lines are normal.
* The build lets `codesign` ask directly: it does not query the keychain first. If the keychain is locked, enter its password once, then choose **Always Allow** for the key. That is two prompts, or one if the keychain is already unlocked.
* If `codesign` asks on every build, the **Always Allow** grant did not stick. Open Keychain Access → `ykvera-signing` → Keys → the ykVera key → Get Info → Access Control and add `/usr/bin/codesign`, or repeat the first build and choose **Always Allow**.
* The keychain locks when the Mac sleeps and after six hours. The next build then asks for its password.

To check that the signature is stable, the designated requirement must name the same certificate after every build:

```sh
codesign -d -r- dist/ykVera.app
# designated => identifier "it.flare.ykvera" and certificate leaf = H"…"
```

Never commit or share the keychain, a `.p12` backup of the identity, or the keychain password. Whoever has the key can sign as ykVera and inherit its permissions.

## YubiKey setup

A volume's password depends on the secret in the key's slot. **Program two YubiKeys with the same secret**: either one opens every volume, and a lost or broken key costs nothing. If the only key is lost, the volumes are lost too, unless you saved a password for stock VeraCrypt offline.

Generate the secret once, then program one key at a time. Two mistakes to avoid:

* Do **not** run `ykman otp chalresp --generate` on the second key: it creates a different secret, and the backup will not open volumes created with the first key.
* Do **not** run the programming command twice with the same key plugged in: it only overwrites the first key, and you still have no backup.

### 1. YubiKey 1 (primary)

```sh
SECRET=$(openssl rand -hex 20)   # keep it offline if you want to program a spare later
```

Keep this terminal open: `$SECRET` lives only in this shell until YubiKey 2 is programmed.

Plug in YubiKey 1 and program slot 1 (`ykman` asks before overwriting the slot):

```sh
ykman otp chalresp --touch 1 "$SECRET"
```

### 2. YubiKey 2 (backup)

**Unplug YubiKey 1, plug in YubiKey 2**, and run the **same** command with the **same** `$SECRET` in the same shell:

```sh
ykman otp chalresp --touch 1 "$SECRET"
```

That is the part that is easy to get wrong: the command is identical, what changes is the physical key. If you run it again without swapping, you reprogram YubiKey 1.

### Verify the backup

A 64-byte challenge (the same size as a volume salt) must give identical responses on both keys. With YubiKey 1 inserted:

```sh
CHALLENGE=$(printf '00%.0s' $(seq 64))   # 64 zero bytes
ykman otp calculate 1 "$CHALLENGE"
```

Swap to YubiKey 2 and run the second line again. The 40-hex responses must match. If they differ, the keys have different secrets and the backup will not open your volumes: reprogram both with the same secret.

When they match, clear the secret from the shell (`unset SECRET`) — or write it down and keep it offline if you want to program a spare later.

Notes:

* `--touch` requires a tap on every unlock. Use it: without it, any program that can access the key's HID interface can unlock a volume without you touching the key.
* Use the same options on both keys. The fixed-length and variable-length slot modes give different responses for the same challenge.
* The secret is an argument to `ykman`, so it is briefly visible to `ps`. Run this on your own Mac.
* With a single key and a secret that never leaves it, use `ykman otp chalresp --generate --touch 1` instead. Then there is no backup of the secret.

To change the touch setting later, reprogram the slot with the same secret. A different secret makes the existing volumes unopenable.

## Usage

```sh
ykvera create -size 20G -fs exfat -label Vault ~/vault.hc   # touch the key when asked
ykvera mount ~/vault.hc                                     # → /Volumes/Vault
ykvera change-password ~/vault.hc                           # new passphrase or PIM, new salt
ykvera list
ykvera unmount ~/vault.hc                                   # or /Volumes/Vault, or /dev/diskN
ykvera mount -no-yubikey ~/old.hc                           # stock VeraCrypt volume, typed password
```

Aliases: `passwd` and `change` for `change-password`, `umount` and `dismount` for `unmount`, `ls` for `list`.

Flags shared by `create`, `mount` and `change-password`:

* `-slot 1|2`: YubiKey slot (default 1).
* `-passphrase[=VALUE]`: add a second factor. With no value you are prompted, and `create` asks twice. **Recommended**: the YubiKey is something you have, the passphrase is something you know, if the key is stolen, the passphrase is what still protects the volume. The passphrase is never part of the VeraCrypt password: it is mixed with the YubiKey response by PBKDF2-SHA512 (see [Password format](#password-format)). A value on the command line works for scripts, but it is then visible in `ps` and in the shell history, so prefer the prompt.
* `-pim N`: VeraCrypt PIM (default 0).

`create`:

* `-size N`: volume size such as `500M` or `20G` (required).
* `-cipher aes|serpent|twofish` (default `aes`). AES uses the CPU's AES instructions and is much faster. Serpent and Twofish exist for compatibility.
* `-fs exfat|hfs|apfs` (default `exfat`). exFAT also works on Windows and Linux. A bare APFS container does not mount through `hdiutil`, so use exFAT or HFS+ for mountable volumes.
* `-label NAME` (default `YKVERA`).
* `-quick`: skip filling the volume with encrypted zeros. Faster, but the unused space stays visibly zero.
* `-no-format`: create only the encrypted container.

`mount`:

* `-ro`: read-only.
* `-mountpoint DIR` (default `/Volumes/<label>`).
* `-f`: stay in the foreground, Ctrl-C unmounts.
* `-no-yubikey`: unlock with a typed VeraCrypt password instead of the YubiKey (see [Opening a volume without the YubiKey](#opening-a-volume-without-the-yubikey)). It cannot be combined with `-slot` or `-passphrase`.

`change-password`:

* `-passphrase`: the current passphrase, prompted. It is kept unless you choose otherwise.
* `-new-passphrase`: set a new passphrase (prompted twice).
* `-no-new-passphrase`: remove the passphrase.
* `-new-pim N`: new PIM (default: keep the current one).
* `-no-yubikey`: the current password is a typed VeraCrypt password, prompted, not the YubiKey. This is how you adopt an existing volume.
* `-old-password-stdin`: like `-no-yubikey`, but read the current password from stdin.
* `-new-no-yubikey`: set a typed VeraCrypt password (prompted twice) instead of the YubiKey. The volume no longer needs the key (see [Releasing a volume](#releasing-a-volume)).

`unmount` takes `-force` to detach even when files are open. The background server logs to `$TMPDIR/ykvera-<uid>.log`.

## Changing the password

`ykvera change-password` generates a new salt, derives the new password from the YubiKey (plus the passphrase, if any) and rewrites the primary and backup headers. The master key and the data do not change, so it is fast. The volume must be unmounted.

Do not change the password with stock VeraCrypt: it picks its own salt, and the YubiKey password would no longer open the volume.

To move a volume to another YubiKey with a different secret:

1. With the old key connected, print the current volume password as described in [Opening a volume with stock VeraCrypt](#opening-a-volume-with-stock-veracrypt) (add `-passphrase` if the volume has one, and `-pim N` if you changed the PIM), and copy it into a password manager.
2. Program the new key.
3. With the new key connected, run `read -s OLD_PASSWORD` and paste the printed password (it is not echoed), then `printf '%s\n' "$OLD_PASSWORD" | ykvera change-password -old-password-stdin vol.hc`, and finally `unset OLD_PASSWORD`.

## Password format

Without a passphrase, the VeraCrypt password is the lowercase hex of the 20-byte YubiKey response (40 characters). With a passphrase it is

```
hex(PBKDF2-HMAC-SHA512(password = passphrase, salt = "ykvera-v2" || response, 500000 iterations, 32 bytes))
```

(64 characters). This is password format v2. The printed password does not contain the passphrase, which matters if the passphrase is also used elsewhere. Recovering the passphrase from that password needs the YubiKey response and one slow PBKDF2 per guess.

ykvera 1.0.0 and 1.0.1 used format v1: the hex response followed by the passphrase in clear. A volume with a passphrase in format v1 is updated to v2 automatically, by the app or the CLI, the first time it is mounted read-write, and before the password is printed for stock VeraCrypt. The update rewrites only the two headers and keeps the salt, so it needs no extra touch and leaves the data alone. The log says `Updated <file> from password format v1 to v2.` A read-only mount does not change the volume. Volumes without a passphrase are the same in both formats.

ykvera 1.0.0 and 1.0.1 cannot open an updated volume: update ykvera on every Mac you use.

## Adopting an existing volume

`change-password -no-yubikey` (or `-old-password-stdin`) can also adopt a VeraCrypt volume that uses a supported cipher and KDF. The data is not touched: only the headers are re-encrypted, with a new salt and the YubiKey password. In the app, choose **VeraCrypt password** as the current access and **YubiKey** as the new one. The new passphrase then offers **None** and **Set new**: a passphrase typed while **None** is selected is ignored, so choose **Set new** if you want one.

```sh
ykvera change-password -no-yubikey ~/old.hc          # prompts for the current password
printf '%s\n' "$CURRENT_PASSWORD" | ykvera change-password -old-password-stdin ~/old.hc
```

From then on, `ykvera mount ~/old.hc` unlocks it with the YubiKey. If the volume uses an unsupported cipher or KDF, adoption fails and the volume is left unchanged.

## TrueCrypt volumes

ykvera opens TrueCrypt 6.0 and later volumes whose header key uses RIPEMD-160 (TrueCrypt's default) or SHA-512, with AES, Serpent or Twofish. TrueCrypt has no PIM: leave `-pim` at 0.

* `ykvera mount -no-yubikey old.tc` mounts it with its TrueCrypt password and does not change it. The CLI notes that it is a TrueCrypt volume.
* `change-password -no-yubikey` converts it to VeraCrypt while adopting it: both headers are rewritten in the VeraCrypt format (SHA-512, 500000 iterations or the `-new-pim`), the data is not touched. Add `-new-no-yubikey` to keep a typed password instead of the YubiKey. After the conversion, TrueCrypt no longer opens the volume; stock VeraCrypt does.

Copy the volume file before converting it. Whirlpool, cascades and volumes from TrueCrypt before 6.0 are not supported: the mount and the conversion fail and the volume is left unchanged. A wrong password and an unsupported format give the same error.

## Releasing a volume

`change-password -new-no-yubikey` does the opposite of adopting: the volume gets a typed VeraCrypt password, with a new salt, and no longer needs the YubiKey. Stock VeraCrypt and `ykvera mount -no-yubikey` open it. In the app, choose **VeraCrypt password** as the new access and confirm. Use a long password: anyone who has it can open the volume.

```sh
ykvera change-password -passphrase -new-no-yubikey ~/vault.hc   # -passphrase only if the volume has one
```

## Opening a volume without the YubiKey

`ykvera mount -no-yubikey vol.hc` asks for a VeraCrypt password and never uses the YubiKey. In the app, tick **Use VeraCrypt password (no YubiKey)** in the Mount sheet; the option is off again the next time the sheet opens. The volume is not changed. Use it for:

* stock VeraCrypt volumes: ykVera mounts them through the bundled FUSE-T, so macFUSE is not needed. Keyfiles are not supported;
* recovery: if no YubiKey can be used, the password printed by `show-password` (below) opens the volume in ykVera too.

Add `-pim N` if the volume has a PIM. A wrong password fails with a hint that the volume may need the YubiKey.

## Opening a volume with stock VeraCrypt

The backup is a second YubiKey with the same secret (see [YubiKey setup](#yubikey-setup)): either key opens every volume. A saved password for stock VeraCrypt covers the case where neither key can be used.

`ykvera show-password vol.hc` prints the password to type into stock VeraCrypt: 40 characters, or 64 if the volume has a passphrase (add `-passphrase`; add `-pim N` only if you changed the PIM, the default 0 can be omitted; `-slot` selects the YubiKey slot). Save the PIM with the password, stock VeraCrypt asks for both. The command is CLI-only, asks for an explicit `REVEAL` confirmation, and needs the YubiKey. The password stays in the terminal scrollback, so clear it when you are done and do not redirect the output to a file.

## Benchmark

`ykvera bench` measures single-core sector encryption for the ciphers ykvera uses. On macOS it also measures AES-XTS through Apple CommonCrypto, after a self-test that checks its output against the portable implementation. CommonCrypto is used only for this benchmark.

## Security notes

* Use a passphrase on important volumes. It is optional, but the YubiKey is only a possession factor: if the key is stolen and the volume has no passphrase, whoever has the key and the volume can decrypt it. With a passphrase, they also need something you know. Use a strong one, the KDF slows guessing but does not rescue a short passphrase.
* The secret stored in the YubiKey is what unlocks the volume: the key is only where the secret is kept. With the secret and the volume file, a volume without a passphrase can be opened; with a passphrase, both the secret and the passphrase are needed. Program a second YubiKey with the same secret, and keep any written copy of the secret offline.
* A password printed for stock VeraCrypt opens the volume by itself, without the YubiKey: anyone who has it can open the volume. Keep it offline, like the key.
* Use `--touch` (see [YubiKey setup](#yubikey-setup)).
* A mounted volume stays mounted until you unmount it. There is no automatic unmount on sleep or screen lock yet.
* XTS does not authenticate data. Someone with write access to the volume file can move or copy sectors without being detected. VeraCrypt has the same property.
* A volume released with `-new-no-yubikey`, or a stock volume opened with `-no-yubikey`, is protected only by its password. Use a long one: VeraCrypt warns below 20 characters, and ykvera does too.
* `sudo ykvera mount` makes the volume readable by all local users (`allow_other`).

## Tests

`go test ./...` runs on macOS and Linux, the `*_darwin_test.go` files run on macOS only. The tests cover:

* real VeraCrypt and TrueCrypt (RIPEMD-160 and SHA-512, header v4 and v5) volumes from cryptsetup's test suite (`internal/vc/testdata`), including their conversion to VeraCrypt,
* wrong password and wrong PIM,
* create, reopen, unaligned writes, fallback to the backup header, and refusal to overwrite an existing file,
* rekey: changing the password and PIM, rotating the salt, repairing a damaged primary header, adopting a volume,
* unlocking without the YubiKey: mounting stock volumes, recovery with the printed password, adopting and releasing a volume, and that the helper never asks the YubiKey in that mode,
* password formats: the v2 derivation against an independent reference value, the automatic update from v1 (also after an interrupted update), the printed password never containing the passphrase,
* the YubiKey protocol against a simulated key, including the touch wait,
* `hdiutil` plist parsing,
* CommonCrypto XTS output against the portable implementation (`go test ./internal/ccxts`).

`bash scripts/test-passphrase.sh` compiles the real `AppModel` with a fake clock and checks that the in-memory passphrase expires after 180 seconds and that editing it restarts the timer. It also checks that mounting with a VeraCrypt password never requests Input Monitoring, is not remembered between mounts and never sends the YubiKey passphrase. `python3 scripts/build-app.py` runs this integration test (and the helper line-reader test) before signing the app.

## Layout

```
cmd/ykvera            CLI, hidden commands __serve (background FUSE server) and __gui (JSON for the app)
internal/vc           VeraCrypt and TrueCrypt header formats, PBKDF2, XTS sector I/O, creation, rekey
internal/yk           YubiKey HMAC-SHA1 challenge-response (macOS HID)
internal/mount        FUSE image server, hdiutil attach and detach, mount state files
internal/ccxts        AES-XTS through Apple CommonCrypto (benchmark and self-test)
gui/                  ykVera.app: SwiftUI interface and HID transport (see gui/README.md)
third_party/cgofuse   cgofuse fork with the static FUSE-T link
third_party/fuse-t    vendored FUSE-T files (not tracked by git, see Bundled FUSE-T)
scripts/              build.py, build-app.py, fuset.py, vendor-fuse-t.sh, signing and icon tools
```

## License

ykvera is written by [flare](https://github.com/flareita).

ykvera is licensed under the Apache License, Version 2.0, see `LICENSE` and `NOTICE`. Third-party components and the GPL-2.0 test fixtures are documented in `THIRD_PARTY_NOTICES.md`.

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykvera is not affiliated with, endorsed by, or sponsored by IDRIX, AM Crypto, or the VeraCrypt and TrueCrypt projects. "VeraCrypt" describes format compatibility only.

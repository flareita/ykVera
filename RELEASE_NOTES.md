# Release notes

## 1.1.0

### Unlock without the YubiKey

- **Mount** has a "Use VeraCrypt password (no YubiKey)" option, and the CLI
  has `ykvera mount -no-yubikey`. It opens:
  - stock VeraCrypt volumes, through the bundled FUSE-T, without macFUSE;
  - a ykVera volume whose key is lost, using the password saved from
    `ykvera show-password`.

  The volume is never changed. The option is off every time the Mount sheet
  opens, and the typed password is never mixed with the YubiKey passphrase.
- **Change password** has a choice for the current and the new access:
  YubiKey or VeraCrypt password.
  - VeraCrypt password → YubiKey adopts an existing volume, as
    `-old-password-stdin` already did from the CLI.
  - YubiKey → VeraCrypt password releases a volume, so it no longer needs the
    key. This needs an explicit confirmation, and passwords shorter than 20
    characters get VeraCrypt's warning.
  - The CLI has `change-password -no-yubikey` and `-new-no-yubikey`.
    `-old-password-stdin` still works.
- New volumes always use the YubiKey.
- A wrong password now hints that the volume may use the other kind of
  unlock.

### TrueCrypt volumes

- TrueCrypt 6.0 and later volumes with a RIPEMD-160 (TrueCrypt's default) or
  SHA-512 header key now open with `mount -no-yubikey` or the app's
  "Use VeraCrypt password" option. TrueCrypt has no PIM.
- Adopting one with change-password converts it to the VeraCrypt format.
  Only the two headers are rewritten. After that, TrueCrypt no longer opens it.
- Whirlpool, cascades and volumes from TrueCrypt before 6.0 are still not
  supported.
- When macOS finds no filesystem to mount, the hint now covers existing
  volumes too: NTFS mounts only with `-ro`, and a journaled HFS+ volume that
  was not unmounted cleanly mounts only read-write, so its journal can be
  replayed.

### Permissions

- Input Monitoring is no longer requested at launch. ykVera asks for it the
  first time an action uses the YubiKey, so mounting with a VeraCrypt
  password never shows the prompt.
- The dashboard shows "Input Monitoring not granted" instead of
  "YubiKey not found" while the permission is missing.

## 1.0.2

### Security

- The VeraCrypt password of a volume with a passphrase no longer contains
  the passphrase in clear (password format v2). It is now
  `hex(PBKDF2-HMAC-SHA512(passphrase, "ykvera-v2" || response, 500000, 32))`,
  so a printed password cannot expose a passphrase that is also used elsewhere.
- Volumes with a passphrase created by 1.0.0 or 1.0.1 (format v1) are updated
  to v2 automatically the first time they are mounted read-write, from the
  app or the CLI. Only the two headers are rewritten: the salt and the data
  stay, and no extra touch is needed. The log notes the update. Volumes
  without a passphrase are unchanged.
- The 88-byte passphrase limit is gone.

### Compatibility

- ykVera 1.0.0 and 1.0.1 cannot open a volume once it has been updated:
  update ykVera on every Mac you use.

## 1.0.1

### Fixes

- fix showing "That file already exists" while a new volume is being
  created. The warning is still shown when the chosen file genuinely exists.
- Create now asks for the passphrase twice, validates that the two values
  match and lets you reveal either field with an eye button.
- Drag a `.hc`, `.tc` or `.vc` volume onto the window or open it with
  Finder's **Open With**  to open the Mount sheet with the path preset.
- The shared passphrase is kept only in memory and is cleared after about
  three minutes without use.
- Creating a volume never overwrites an existing file. The app and CLI stop
  and ask you to remove the old file explicitly.
- Closing the Log no longer resizes the window or makes the dashboard slide
  towards the centre; the pane keeps a fixed height.

### Changes

- About now shows `© Flare 2026` and a link to <https://www.flare.it>.

## 1.0.0

First public release.

### Highlights

- macOS app and `ykvera` CLI to create, mount, and change VeraCrypt volumes
  unlocked by a YubiKey (HMAC-SHA1 challenge-response) instead of a typed
  password.
- The resulting files are ordinary VeraCrypt volumes. A volume created by
  ykvera was opened successfully with **VeraCrypt on Windows**.
- AES, Serpent, or Twofish in XTS mode, with PBKDF2-HMAC-SHA512 and an optional
  PIM.
- exFAT by default, so a volume can be used on macOS, Windows, and Linux, HFS+
  and APFS are also available (a bare APFS container may not mount through
  `hdiutil`).
- Adopt an existing VeraCrypt volume, change the password/PIM without
  re-encrypting the data, and print the recovery password with the CLI-only
  `show-password` command.
- FUSE-T is bundled and linked statically: no macFUSE kernel extension to
  install.

### Security note: use a passphrase

The passphrase is optional but recommended. The YubiKey is something you have, 
the passphrase is something you know. If the key is stolen and the volume has
no passphrase, whoever has the key and the volume can decrypt it. With a
passphrase, both are required. Use a strong one: the KDF slows guessing but
does not save you from a short passphrase.

### Why there is a GUI

ykvera started as a command-line tool. On macOS, talking to the YubiKey's HID
interface requires **Input Monitoring**, which also allows reading the keyboard.
Granting that to a terminal would extend the permission to every program
started from that terminal. The app owns the HID interface instead, so the
permission is scoped to ykVera. The CLI remains available for recovery and
scripting, commands that touch the key need Input Monitoring on the terminal.

### Compatibility and verification

- A ykvera-created volume was opened with stock VeraCrypt on Windows.
- The test suite opens real VeraCrypt and TrueCrypt volumes and checks
  creation, rekeying, adoption, and backup-header fallback (`go test ./...`).
- Requires macOS 13 or later.

### Known limitations

- macOS only, Linux is not implemented yet.
- No in-place encryption of existing plaintext: create a volume and copy the
  data in.
- No hidden volumes, keyfiles, TrueCrypt mode, cascades, other hashes, or
  Argon2.
- Volumes with sector sizes other than 512 bytes are not supported.
- Builds without a maintainer signing identity are ad-hoc signed, so macOS asks
  for Input Monitoring and Network Volumes again after each rebuild.

### License

Apache License 2.0. Third-party notices and the full license texts are in
`THIRD_PARTY_NOTICES.md` and `LICENSES/`.

# ykVera.app

A small native macOS front end for ykvera. The app talks to the YubiKey over IOKit HID, so macOS grants Input Monitoring to the app rather than to a terminal. The bundled Go helper, `ykvera-helper`, does the VeraCrypt work.

## Requirements

* macOS. FUSE-T is bundled with the helper: it is linked statically and its mount program is installed under `~/.fuse-t` on first use. Create and mount need it, change password does not.
* A YubiKey with an HMAC-SHA1 secret in slot 1 or 2.

## What it does

* A dashboard with the status, the mounted volumes, a log and one row of action buttons: **Create…**, **Mount**, **Change password…** and **Permissions…**.
* The three operation buttons open sheets with their fields and close when they succeed. A small circular-arrow button next to **Quit** refreshes the mounted-volume list, the app also refreshes automatically.
* Refreshes are silent and the log pane has a fixed height with internal scrolling, so new lines do not resize the window.
* Drag a volume onto the window, or use Finder's **Open With**, to open the Mount sheet with the file path filled in.
* Passphrases are typed into secure fields and are not written to disk. Create asks for the passphrase twice and has an eye button to reveal it; the Create button stays disabled until the two values match.
* The shared passphrase stays only in memory and is forgotten after about 3 minutes without use.
* Create defaults to exFAT, because a bare APFS container may not mount.
* Slot 1 is the default, slot 2 can be selected.
* Mount can use a typed VeraCrypt password instead of the YubiKey, for stock VeraCrypt volumes, TrueCrypt 6.0+ volumes (RIPEMD-160 or SHA-512) or recovery. The option is off every time the sheet opens, and the password is forgotten when the sheet closes.
* Change password chooses the current and the new access: YubiKey or VeraCrypt password. Moving from the YubiKey to a password needs an explicit confirmation.
* Volumes with a passphrase made by ykVera 1.0.0 or 1.0.1 are updated to the current password format the first time they are mounted read-write, without a question or an extra touch (see the [main README](../README.md#password-format)).
* Errors, the permission state and password format updates are logged to `~/Library/Logs/ykVera.log`.

## Build

```sh
python3 scripts/build-app.py          # builds dist/ykVera.app
bash scripts/build-dmg.sh             # builds dist/ykVera-<version>.dmg
open dist/ykVera.app
```

The DMG contains `ykVera.app` and an `Applications` link, ready for the usual drag-to-Applications install.

* Without a maintainer keychain, the app is signed ad-hoc: no keychain and no password are needed. macOS asks for Input Monitoring and Network Volumes again after every rebuild.
* Maintainers keep a stable identity with `scripts/make-signing-cert.sh`. See the [main README](../README.md#for-maintainers).
* Before signing, the build runs a regression test of the helper's JSON reader against a fake helper that emits many lines.

## Permissions

macOS grants these per app and per user account. Restart ykVera after changing them.

* **Input Monitoring**: needed to open the YubiKey's HID interface. The app asks the first time an action uses the YubiKey (Create, Mount with the YubiKey, Change password with the YubiKey, Test YubiKey), not at launch: mounting with a VeraCrypt password never needs it. Until it is granted, the dashboard shows "Input Monitoring not granted" instead of the YubiKey state. If you denied it, use the buttons in the Permissions sheet.
* **Files and Folders → Network Volumes**: FUSE-T exposes the decrypted image as a network volume. There is no public API to request this permission, so macOS prompts on the first mount or create. The app shows a Settings button when the helper reports a permission error.
* **Local Network**: only with FUSE-T's SMB backend.

## JSON protocol

The app starts `Contents/MacOS/ykvera-helper __gui` and writes one request line to its stdin. The helper writes newline-delimited JSON to stdout: progress events, then one final response. HID requests travel the other way over the same stdin stream.

Request:

```json
{"action":"mount","file":"/Users/me/vault.hc","slot":1,"pim":0,"passphrase":"..."}
```

Actions: `mount`, `unmount`, `list`, `create`, `change-password`.

Without the YubiKey, `mount` and `change-password` take `"no_yubikey":true` and the VeraCrypt password in `"password"`, instead of `slot` and `passphrase`. `change-password` takes `"new_no_yubikey":true` and `"new_password"` to set a VeraCrypt password as the new access. The helper then sends no `hid` event for that side. `create` refuses `no_yubikey`.

Printing the password for stock VeraCrypt is deliberately not part of the GUI protocol. Use the CLI in a terminal, it requires an interactive terminal and a typed confirmation.

Events:

```json
{"event":"hid","slot":1,"challenge":"<base64 64-byte salt>"}
{"event":"progress","done":250000000,"total":524288000}
```

The app answers a `hid` event with `{"hid_response":"<base64 20-byte HMAC>"}`, or with `{"hid_error":"..."}`. The helper computes the volume password from the response and the passphrase. In GUI mode it never opens the YubiKey itself.

Final response:

```json
{"ok":true,"state":{"volume":"...","dev":"/dev/disk5","mount_points":["/Volumes/Vault"]}}
{"ok":false,"error":"..."}
```

`mount` and `change-password` add `"updated":true` when they moved the volume from password format v1 to v2.

## Layout

```
gui/YubiKeyHID.swift    IOKit HID transport and the YubiKey frame protocol
gui/HelperRunner.swift  starts the helper, reads its JSON, answers HID requests
gui/AppModel.swift      app state and actions
gui/YkVeraApp.swift     SwiftUI views and sheets
gui/Info.plist          bundle metadata (it.flare.ykvera)
gui/AppIcon.icns        app icon
gui/helpertest/         regression test for the JSON reader (run by build-app.py)
gui/hidtest/            command-line HID harness, not bundled
scripts/build-app.py    builds dist/ykVera.app
scripts/make-icon.swift, scripts/make-icns.py    regenerate the icon (manual)
```

The helper is called `ykvera-helper`, not `ykvera`: macOS file systems are case-insensitive, so `ykvera` and the app executable `ykVera` would collide.

## Development harnesses

```sh
# Runs `list` through the same process and JSON code as the app.
swiftc -O -o /tmp/yk-helpertest gui/YubiKeyHID.swift gui/HelperRunner.swift \
  gui/helpertest/main.swift -framework IOKit -framework Foundation
/tmp/yk-helpertest dist/ykVera.app/Contents/MacOS/ykvera-helper

# Sends one 64-byte challenge (128 hex characters) to a slot and prints the response.
swiftc -O -o /tmp/yk-hidtest gui/YubiKeyHID.swift gui/hidtest/main.swift \
  -framework IOKit -framework Foundation
/tmp/yk-hidtest 1 <128 hex characters>
```

The HID harness uses the terminal's Input Monitoring grant, not the app's.

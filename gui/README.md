# ykVera.app

Superminimal native macOS frontend for ykvera. It exists mainly so macOS grants
**Input Monitoring** to ykVera itself instead of the terminal: the Swift app talks
to the YubiKey over IOKit HID, while the bundled Go helper does the VeraCrypt work.

## What it does

- The main window is a small dashboard: status, mounted volumes, log, and action
  buttons. It has no volume/passphrase fields.
- **Create…**, **Mount…**, **Show password…** and **Change password…** open
  sheets with all the fields for that operation.
- Create, Mount and Change password show progress and close on success; Show
  password stays open so the password can be copied.
- Mount/unmount the selected volume; the mounted list comes from ykvera's state
  files. Create defaults to exFAT (a bare APFS raw container may not mount).
- Slot 1 is the default; slot 2 remains selectable but is reserved on this YubiKey.
- The app logs launch/permission/operation failures to `~/Library/Logs/ykVera.log`.

The Swift app owns the YubiKey HID interface (so macOS grants Input Monitoring to
the app, not the terminal); the bundled Go helper does the VeraCrypt work.

## Layout

```
gui/YubiKeyHID.swift    IOKit HID transport + YubiKey frame protocol
gui/HelperRunner.swift  launches the Go helper, JSON/NDJSON, answers HID requests
gui/AppModel.swift      app state and actions (mount/create/password/permissions)
gui/YkVeraApp.swift     SwiftUI views and sheets
gui/Info.plist          bundle metadata (it.flare.ykvera)
gui/AppIcon.icns        orange rounded square with a white "yK"
gui/hidtest/main.swift  command-line HID harness, not bundled
scripts/build-app.py    builds dist/ykVera.app (Go helper + Swift app + codesign)
scripts/make-icon.swift draws the icon PNGs (run manually to change the design)
scripts/make-icns.py    assembles gui/AppIcon.icns from the PNGs
```

The bundled helper is called `ykvera-helper`, not `ykvera`: macOS volumes are
case-insensitive, so `ykvera` and the app executable `ykVera` would collide.

## Build and run

```sh
python3 scripts/build-app.py
open dist/ykVera.app
```

`build-app.py` runs a small regression test before signing: it compiles
`gui/helpertest` and feeds it `gui/helpertest/fake-helper.sh`, which emits many
NDJSON stdout and stderr lines like create/mount do.

`build-app.py` copies `gui/AppIcon.icns` into the bundle; if the icon is missing it
regenerates it with `make-icon.swift` and `make-icns.py`.

Ad-hoc signatures change on every build, so macOS may forget Input Monitoring and
Network Volumes. Run this once in your normal Terminal (not from a restricted or
headless shell):

```sh
cd /Users/admin/Scripts/ykVera
bash scripts/make-signing-cert.sh
python3 scripts/build-app.py
```

The script creates a local self-signed Code Signing identity in a dedicated
keychain, trusts it, and `build-app.py` uses it automatically on every build. If
the trust prompt appears, approve it. If the script says the certificate is not
trusted, open Keychain Access → login → `ykVera Self Signed` → Trust → Code
Signing → Always Trust, then rerun the build.

Grant Input Monitoring and Network Volumes one final time after switching from
ad-hoc to the stable identity; subsequent rebuilds keep the same identity. The
YubiKey test and all volume operations default to slot 1; touch the YubiKey when
prompted.

## Permissions

macOS grants these per app **and per user account**:

- **Input Monitoring** — opening the YubiKey HID interface. Requested at launch
  with `IOHIDRequestAccess`; if denied, use the app's Settings buttons.
- **Files and Folders → Network Volumes** — FUSE-T exposes the decrypted image as
  an NFS volume. There is no public API to request it: the prompt appears on the
  first mount/create, and the app shows the Settings button if the helper reports
  a permission failure.
- **Local Network** — only if FUSE-T is switched to its SMB backend.

Restart ykVera after changing permissions.

## JSON protocol

The app launches `Contents/MacOS/ykvera-helper __gui`, writes one request line to
stdin, and reads newline-delimited JSON from stdout. HID requests go in the other
direction on the same stdin stream.

Request:

```json
{"action":"mount","file":"/Users/me/vault.hc","slot":1,"pim":0,"passphrase":"..."}
```

Actions: `mount`, `unmount`, `list`, `create`, `show-password`,
`change-password`.

Events:

```json
{"event":"hid","slot":1,"challenge":"<base64 64-byte salt>"}
{"event":"progress","done":250000000,"total":524288000}
```

The app answers a HID event with:

```json
{"hid_response":"<base64 20-byte HMAC>"}
```

or `{"hid_error":"..."}`. The Go side composes `hex(response) + passphrase` and
never opens the YubiKey in GUI mode, so the app is the only process that needs
Input Monitoring.

Final response:

```json
{"ok":true,"state":{"volume":"...","dev":"/dev/disk5","mount_points":["/Volumes/Vault"]}}
{"ok":false,"error":"..."}
```

## Helper protocol harness

```sh
swiftc -O -o /tmp/yk-helpertest gui/YubiKeyHID.swift gui/HelperRunner.swift \
  gui/helpertest/main.swift -framework IOKit -framework Foundation
/tmp/yk-helpertest dist/ykVera.app/Contents/MacOS/ykvera-helper
```

It runs the `list` action through the same process/JSON plumbing as the app.

## HID harness

```sh
swiftc -O -o /tmp/yk-hidtest gui/YubiKeyHID.swift gui/hidtest/main.swift \
  -framework IOKit -framework Foundation
/tmp/yk-hidtest 1 <128 hex chars>
```

The harness uses the terminal's Input Monitoring grant; the app bundle is what
matters for the final UX.

# YkVera.app

Superminimal native macOS frontend for ykvera. It exists mainly so macOS grants
**Input Monitoring** to YkVera itself instead of the terminal: the Swift app talks
to the YubiKey over IOKit HID, while the bundled Go helper does the VeraCrypt work.

## Current milestone

- Native app bundle, permissions screen, and a YubiKey test button.
- Swift port of the YubiKey OTP HMAC-SHA1 challenge-response protocol.
- Hidden `ykvera __gui` helper with a JSON/NDJSON protocol and a GUI→Go HID callback.

The mount/unmount/create/change-password UI is the next milestone.

## Layout

```
gui/YubiKeyHID.swift    IOKit HID transport + YubiKey frame protocol
gui/YkVeraApp.swift     SwiftUI app (permissions + YubiKey test)
gui/Info.plist          bundle metadata (it.flare.ykvera)
gui/hidtest/main.swift  command-line HID harness, not bundled
scripts/build-app.py    builds dist/YkVera.app (Go helper + Swift app + codesign)
```

The bundled helper is called `ykvera-helper`, not `ykvera`: macOS volumes are
case-insensitive, so `ykvera` and the app executable `YkVera` would collide.

## Build and run

```sh
python3 scripts/build-app.py
open dist/YkVera.app
```

`build-app.py` signs ad-hoc by default. Ad-hoc signatures change on every build,
so macOS may forget the Input Monitoring grant after a rebuild. For a stable
signature, create a self-signed **Code Signing** certificate in Keychain Access
(Certificate Assistant → Create a Certificate → Self Signed Root → Code Signing),
trust it for code signing, and build with:

```sh
python3 scripts/build-app.py --identity "YkVera Self Signed"
```

Then grant the app the permissions it asks for and press **Test slot 1**; touch
the YubiKey when prompted.

## Permissions

macOS grants these per app **and per user account**:

- **Input Monitoring** — opening the YubiKey HID interface. Requested at launch
  with `IOHIDRequestAccess`; if denied, use the app's Settings buttons.
- **Files and Folders → Network Volumes** — FUSE-T exposes the decrypted image as
  an NFS volume. There is no public API to request it: the prompt appears on the
  first mount/create, and the app shows the Settings button if the helper reports
  a permission failure.
- **Local Network** — only if FUSE-T is switched to its SMB backend.

Restart YkVera after changing permissions.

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

## HID harness

```sh
swiftc -O -o /tmp/yk-hidtest gui/YubiKeyHID.swift gui/hidtest/main.swift \
  -framework IOKit -framework Foundation
/tmp/yk-hidtest 2 <128 hex chars>
```

The harness uses the terminal's Input Monitoring grant; the app bundle is what
matters for the final UX.

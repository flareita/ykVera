# Third-party notices: ykVera for Linux

ykVera is licensed under the Apache License, Version 2.0 (see `LICENSE`). It
is free software for everyone and is not sold. This file lists the third-party
components of the Linux build: the CLI `ykvera-linux` and the GNOME app
`ykVera`. The release archive has the license texts in `licenses/`. In the
repository they are in `LICENSES/` and `platform/linux/licenses/`.

The macOS build has its own list in the root `THIRD_PARTY_NOTICES.md`. FUSE-T,
libfuse, cgofuse and go-hid are macOS only and are not part of the Linux
build.

## Dependencies

| Module | Version | License | Copyright | Used for |
|---|---|---|---|---|
| `github.com/diamondburned/gotk4/pkg` | v0.1.0 | MPL-2.0 | © diamondburned and the gotk4 contributors | GTK4 bindings (app only) |
| `github.com/diamondburned/gotk4-adwaita/pkg` | v0.0.0-20250223021911-503726bcfce6 | MPL-2.0 | © diamondburned and the gotk4 contributors | libadwaita bindings (app only) |
| `go4.org/unsafe/assume-no-moving-gc` | v0.0.0-20231121144256-b99613f794b6 | BSD-3-Clause | © 2020 Brad Fitzpatrick | used by gotk4 (app only) |
| `github.com/godbus/dbus/v5` | v5.2.4 | BSD-2-Clause | © 2013 Georg Reinke, Google | udisks2 over D-Bus |
| `github.com/go-encryptions/serpent` | v0.4.1 | BSD-3-Clause | © 2026 go-encryptions | Serpent block cipher |
| `github.com/go-encryptions/xts` | v0.4.1 | BSD-3-Clause | © 2026 the go-encryptions/xts authors | XTS mode for volume headers |
| `golang.org/x/crypto` | v0.59.0 | BSD-3-Clause | © 2009 The Go Authors | PBKDF2, Twofish |
| `golang.org/x/sync` | v0.0.0-20210220032951-036812b2e83c | BSD-3-Clause | © 2009 The Go Authors | used by gotk4 (app only) |
| `golang.org/x/sys` | v0.50.0 | BSD-3-Clause | © 2009 The Go Authors | system calls |
| `golang.org/x/term` | v0.48.0 | BSD-3-Clause | © 2009 The Go Authors | CLI passphrase prompt |

License texts:

* `MPL-2.0-gotk4.txt`
* `BSD-3-Clause-go4-unsafe.txt`
* `BSD-2-Clause-godbus.txt`
* `BSD-3-Clause-go-encryptions-serpent.txt`
* `BSD-3-Clause-go-encryptions-xts.txt`
* `BSD-3-Clause-Go.txt`

gotk4 and gotk4-adwaita are compiled into `ykVera` without changes. Their
source code is available under MPL-2.0 at
<https://github.com/diamondburned/gotk4> and
<https://github.com/diamondburned/gotk4-adwaita>.

## System libraries

The app links at run time to GTK 4, libadwaita, GLib and the other libraries
of the desktop, which are LGPL-2.1-or-later. They are provided by the Linux
distribution and are not redistributed with ykVera. Mounting uses udisks2 and
the kernel's dm-crypt, also provided by the system.

## YubiKey protocol

The YubiKey OTP HID framing, CRC16 and HMAC-SHA1 challenge-response in
`internal/yk/` follow Yubico's `ykpers` (`ykcore.c`). To the extent that code
is derived from ykpers, it is used under the BSD-2-Clause license.
Copyright © 2008-2014 Yubico AB and contributors. Text:
`BSD-2-Clause-ykpers.txt`.

## VeraCrypt / TrueCrypt

ykVera is an independent implementation of a subset of the VeraCrypt volume
format. The Linux build does not include, link against or redistribute
VeraCrypt or TrueCrypt code.

## Trademarks

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykVera is
not affiliated with, endorsed by or sponsored by IDRIX, AM Crypto or the
VeraCrypt or TrueCrypt projects. "VeraCrypt" is used only to describe format
compatibility.

YubiKey is a trademark of Yubico AB. Linux is a registered trademark of Linus
Torvalds. GNOME is a trademark of the GNOME Foundation.

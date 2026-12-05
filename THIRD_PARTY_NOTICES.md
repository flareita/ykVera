# Third-party notices

ykvera is licensed under the Apache License, Version 2.0 (see `LICENSE`).
This file lists the third-party components it uses and the material it
incorporates or derives from. Full license texts are in `LICENSES/`.

## Dependencies

| Module | Version | License | Copyright | Used for |
|---|---|---|---|---|
| `github.com/sstallion/go-hid` | v0.15.0 | BSD-2-Clause | © 2025 Steven Stallion | YubiKey HID transport (macOS) |
| `github.com/winfsp/cgofuse` | v1.6.0 (local fork) | MIT | © 2017-2022 Bill Zissimopoulos | FUSE filesystem (macOS) |
| FUSE-T | 1.2.9 | FUSE-T license (free for non-commercial use) | © the FUSE-T authors | FUSE library and `go-nfsv4` mount program, linked statically and embedded |
| libfuse (FUSE-T fork) | 1.2.9 | LGPL-2.1 | © the libfuse authors | Included in FUSE-T's static library |
| `github.com/go-encryptions/serpent` | v0.4.1 | BSD-3-Clause | © 2026 go-encryptions | Serpent block cipher (Serpent-XTS volumes) |
| `github.com/go-encryptions/xts` | v0.4.1 | BSD-3-Clause | © 2026 the go-encryptions/xts authors | XTS mode for AES, Serpent and Twofish volume data and headers |
| `golang.org/x/crypto` | v0.59.0 | BSD-3-Clause | © 2009 The Go Authors | PBKDF2, Twofish, XTS reference in the CommonCrypto self-test |
| `golang.org/x/sys` | v0.50.0 | BSD-3-Clause | © 2009 The Go Authors | system calls |
| `golang.org/x/term` | v0.48.0 | BSD-3-Clause | © 2009 The Go Authors | passphrase prompt |

License texts:

- `LICENSES/BSD-2-Clause-go-hid.txt`
- `LICENSES/MIT-cgofuse.txt`
- `LICENSES/BSD-3-Clause-go-encryptions-serpent.txt`
- `LICENSES/BSD-3-Clause-go-encryptions-xts.txt`
- `LICENSES/BSD-3-Clause-Go.txt`
- `LICENSES/FUSE-T.txt`
- `LICENSES/LGPL-2.1.txt`

The macOS SDK's CommonCrypto framework is used by `internal/ccxts`
(benchmark and self-test only). It is provided by the operating system and is
not redistributed with ykvera.

## cgofuse

`third_party/cgofuse` is a fork of cgofuse v1.6.0. The changes are limited to
linking FUSE-T statically on macOS (`fuse/host_cgo.go` and
`fuse/static_darwin.c`). It remains under the MIT license, see
`LICENSES/MIT-cgofuse.txt`.

## FUSE-T

ykvera links FUSE-T's `libfuse-t.a` statically and embeds its `go-nfsv4`
mount program, so users do not install FUSE-T or macFUSE. The files come from
the official FUSE-T 1.2.9 installer and are not tracked by git,
`scripts/vendor-fuse-t.sh` populates `third_party/fuse-t`.

FUSE-T is free for non-commercial use. Commercial use, or bundling it with
commercial software, requires a commercial license from the FUSE-T authors
(<https://www.fuse-t.org>). The full text is in `LICENSES/FUSE-T.txt`. Obtain
that license before distributing ykvera commercially.

The FUSE-T library includes a fork of libfuse under LGPL-2.1
(<https://github.com/macos-fuse-t/libfuse>). ykvera links it statically, so
LGPL-2.1 section 6 applies: recipients must be able to relink ykvera with a
modified libfuse. The complete ykvera source is in this repository, the
libfuse source is at the URL above, and `scripts/vendor-fuse-t.sh` fetches the
matching static library from the official installer. The full LGPL text is in
`LICENSES/LGPL-2.1.txt`.

## YubiKey protocol

The YubiKey OTP HID framing, CRC16 and HMAC-SHA1 challenge-response
implementation in `internal/yk/` follows the protocol implemented by Yubico's
`ykpers` (`ykcore.c`). To the extent that code is derived from ykpers, it is
used under the BSD-2-Clause license:

- Copyright © 2008-2014 Yubico AB and contributors.
- Full text: `LICENSES/BSD-2-Clause-ykpers.txt`.

## VeraCrypt / TrueCrypt

ykvera is an independent implementation of a subset of the VeraCrypt volume
format. It does not include, link against, or redistribute VeraCrypt or
TrueCrypt code.

One small exception: the macOS FUSE mount option values in
`internal/mount/session_darwin.go` were taken from VeraCrypt's
`src/Driver/Fuse/FuseService.cpp`. VeraCrypt is Copyright © IDRIX / AM Crypto
and is multi-licensed under the Apache License 2.0 and the TrueCrypt License
version 3.0. The VeraCrypt license text, including the TrueCrypt License 3.0,
is reproduced in `LICENSES/VeraCrypt-License.txt`.

To the extent the TrueCrypt License 3.0 applies to that material:

- The product name (`ykvera`) does not contain "TrueCrypt".
- The complete source code is publicly available in this repository.
- The required attribution is: **Portions of this product are based in part
  on TrueCrypt, freely available at <http://www.truecrypt.org/>.**
- All copyright and license notices are retained.

If you prefer a build that carries no TrueCrypt-License obligations, replace
the mount option list in `internal/mount/session_darwin.go` with an
independently written one and remove the reference to VeraCrypt's source in
that file.

## Test fixtures

`internal/vc/testdata/vc_1-sha512-xts-aes`,
`internal/vc/testdata/tc_5-sha512-xts-twofish`,
`internal/vc/testdata/tc_5-ripemd160-xts-aes` and
`internal/vc/testdata/tc_4-ripemd160-xts-aes` come from the cryptsetup test
suite (`tests/tcrypt-images.tar.xz`,
<https://gitlab.com/cryptsetup/cryptsetup>). They are Copyright © the
cryptsetup authors and licensed under GPL-2.0-or-later. Full text:
`LICENSES/GPL-2.0.txt`.

These files are test data only. They are not compiled into, linked into, or
shipped with the `ykvera` binary. The GPL-2.0-or-later terms apply only to
those test files, not to the rest of the project.

## Trademarks

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykvera is
not affiliated with, endorsed by, or sponsored by IDRIX, AM Crypto, or the
VeraCrypt or TrueCrypt projects. "VeraCrypt" is used only to describe format
compatibility.

YubiKey is a trademark of Yubico AB. Apple, macOS, MacFUSE and FUSE-T are
trademarks of their respective owners.

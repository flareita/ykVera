# Third-party notices: ykVera for Windows

ykVera is licensed under the Apache License, Version 2.0 (see `LICENSE`). It
is free software for everyone and is not sold. This file lists the third-party
components of the Windows build. The installer copies the license texts to
`Licenses\` in the install folder. In the repository they are in `LICENSES/`
and `platform/windows/licenses/`.

The macOS build has its own list in the root `THIRD_PARTY_NOTICES.md`. FUSE-T,
libfuse, cgofuse and go-hid are macOS only and are not part of the Windows
build.

## Dependencies

| Module | Version | License | Copyright | Used for |
|---|---|---|---|---|
| `github.com/rodrigocfd/windigo` | v0.0.0-20261128142849-e9e079068b72 | MIT | © 2020-present Rodrigo Cesar de Freitas Dias | Win32 GUI |
| `github.com/go-encryptions/serpent` | v0.4.1 | BSD-3-Clause | © 2026 go-encryptions | Serpent block cipher |
| `github.com/go-encryptions/xts` | v0.4.1 | BSD-3-Clause | © 2026 the go-encryptions/xts authors | XTS mode for volume data and headers |
| `golang.org/x/crypto` | v0.59.0 | BSD-3-Clause | © 2009 The Go Authors | PBKDF2, Twofish |
| `golang.org/x/sys` | v0.50.0 | BSD-3-Clause | © 2009 The Go Authors | Win32 system calls |
| `golang.org/x/term` | v0.48.0 | BSD-3-Clause | © 2009 The Go Authors | CLI passphrase prompt |

License texts:

- `MIT-windigo.txt`
- `BSD-3-Clause-go-encryptions-serpent.txt`
- `BSD-3-Clause-go-encryptions-xts.txt`
- `BSD-3-Clause-Go.txt`

## VeraCrypt driver

The installer includes `veracrypt.sys` from VeraCrypt 1.26.31, unmodified and
with its IDRIX signature. VeraCrypt is Copyright © IDRIX / AM Crypto and is
multi-licensed under the Apache License 2.0 and the TrueCrypt License version
3.0. The license and notices are in `driver\License.txt` and `driver\NOTICE`,
and in `Licenses\VeraCrypt-License.txt`.

To the extent the TrueCrypt License 3.0 applies:

- The product name (ykVera) does not contain "TrueCrypt"
- The complete source code of ykVera is publicly available
- Required attribution: **Portions of this product are based in part on
  TrueCrypt, freely available at <http://www.truecrypt.org/>.**
- All copyright and license notices are retained

## YubiKey protocol

The YubiKey OTP HID framing, CRC16 and HMAC-SHA1 challenge-response in
`internal/yk/` follow Yubico's `ykpers` (`ykcore.c`). To the extent that code
is derived from ykpers, it is used under the BSD-2-Clause license.
Copyright © 2008-2014 Yubico AB and contributors. Text:
`BSD-2-Clause-ykpers.txt`.

## Inno Setup

The installer is built with Inno Setup (<https://jrsoftware.org/isinfo.php>),
Copyright © Jordan Russell and Martijn Laan, under its non-commercial license.
ykVera is distributed free of charge.

## Trademarks

VeraCrypt and TrueCrypt are trademarks of their respective owners. ykVera is
not affiliated with, endorsed by, or sponsored by IDRIX, AM Crypto, or the
VeraCrypt or TrueCrypt projects. "VeraCrypt" is used only to describe format
compatibility.

YubiKey is a trademark of Yubico AB. Windows is a trademark of Microsoft
Corporation.

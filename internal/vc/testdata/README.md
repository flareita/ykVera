`vc_1-sha512-xts-aes` is taken unchanged from the cryptsetup test suite
(https://gitlab.com/cryptsetup/cryptsetup, `tests/tcrypt-images.tar.xz`, GPL-2.0+).
It was created by VeraCrypt: password `aaaaaaaaaaaa`, SHA-512, AES, FAT filesystem
with serial DEAD-BABE.

`tc_5-sha512-xts-twofish` is from the same archive: a TrueCrypt volume with the same
password, SHA-512 (1000 iterations, "TRUE" magic) and Twofish-XTS, holding the same
DEAD-BABE FAT filesystem. It checks Twofish-XTS against real-world output.

`tc_5-ripemd160-xts-aes` (TrueCrypt 7.x, header version 5) and
`tc_4-ripemd160-xts-aes` (TrueCrypt 6.x, header version 4, no sector size field)
are from the same archive: same password, TrueCrypt's default RIPEMD-160 header
key (2000 iterations), AES-XTS, the same DEAD-BABE FAT filesystem.

All these files are distributed under GPL-2.0-or-later. They are test data only: they
are not compiled into, linked into, or shipped with the ykvera binary. See
`../../../LICENSES/GPL-2.0.txt` and `../../../THIRD_PARTY_NOTICES.md`.

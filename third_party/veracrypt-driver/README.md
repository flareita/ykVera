# VeraCrypt driver (vendored, gitignored)

This directory is populated by:

```sh
python3 scripts/vendor-veracrypt-driver.py --arch x64
python3 scripts/vendor-veracrypt-driver.py --arch arm64
python3 scripts/vendor-veracrypt-driver.py --arch all
```

The script downloads the official pinned MSI, verifies its SHA-256, extracts the
unmodified driver package and verifies each file against the hashes in the
script. The resulting `<arch>/` directories contain:

- `veracrypt.sys` — signed by IDRIX; do not modify;
- `veracrypt.cat`, `veracrypt.inf` — kept for completeness;
- `License.txt`, `NOTICE` — VeraCrypt license and notices;
- `MANIFEST.json` — version, source, hashes and timestamp.

The driver binaries are **not tracked by git**. Keep this README tracked and
leave the generated files out of commits.

Pinned version: VeraCrypt 1.26.31. See
`platform/windows/README.md` for the hashes and the installation notes.

The driver is redistributed unmodified under VeraCrypt's Apache-2.0/TrueCrypt
dual license. Do not use the VeraCrypt trademark in the product name.

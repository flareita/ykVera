# Windows installer (placeholder)

The first installer will:

- install the pinned, unmodified, signed `veracrypt.sys` from
  `third_party/veracrypt-driver/<arch>/`;
- create the `veracrypt` kernel service with `SERVICE_SYSTEM_START` and start it;
- install `ykVera.exe` (native Win32 GUI) and `ykvera.exe` (CLI);
- reuse an existing VeraCrypt service instead of replacing it;
- remove only the files it owns on uninstall.

Use WiX v4/v5 or Inno Setup. The service step should invoke a small helper that
calls `windriver.EnsureLoaded`, which verifies the pinned driver, reuses an
existing service or creates `veracrypt` as a kernel driver, starts it and checks
the version. The INF and catalog are not required to start the service.

Not part of the current scaffold.

# ykVera for Linux

ykVera for Linux creates and mounts VeraCrypt volumes that are unlocked with a YubiKey (HMAC-SHA1 challenge-response) instead of a typed password.

The volumes are ordinary VeraCrypt volumes, the same as on macOS and Windows: a volume created on one system opens on the others with the same YubiKey. Stock VeraCrypt and TrueCrypt volumes can also be opened with their password, without a YubiKey.

This is the `ykVera-linux` branch, started from `ykVera-win`. The macOS app and its documentation are in the root [README](../../README.md), the Windows port in [platform/windows](../windows/README.md).

Status: the command line tool `ykvera-linux` is written; the GUI is not.

## How it works

```
salt (first 64 bytes of the volume, unencrypted)
   │  YubiKey HMAC-SHA1, slot 1 (hidraw feature reports)
   ▼
20-byte response
   │  no passphrase:   hex(response), 40 characters
   │  with passphrase: hex(PBKDF2-SHA512(passphrase, "ykvera-v2" || response, 500k)), 64 characters
   ▼
VeraCrypt password
   │  udisks2 (D-Bus): LoopSetup ──► /dev/loopN
   │                   Encrypted.Unlock (cryptsetup TCRYPT) ──► dm-crypt ──► /dev/dm-N
   ▼
Filesystem.Mount ──► /media/$USER/<label>
```

* The password is derived exactly as on macOS and Windows.
* The kernel decrypts the volume (dm-crypt), as the VeraCrypt driver does on Windows. There is no FUSE and no background process: the volume stays mounted until you unmount it.
* udisks2 does the privileged work. Its default polkit policy allows the user of the active local session (desktop or text console) to set up a loop device for a file they can open, unlock it, format it and mount it, without a password. Over SSH or from an inactive session, polkit asks for the administrator password.
* Before udisks sees a volume, ykVera opens its header in Go: a wrong YubiKey or passphrase is reported before anything is set up, and v1 volumes with a passphrase are moved to v2 on a read-write mount.
* TrueCrypt volumes mount directly: cryptsetup still supports them.
* Create writes the volume in Go, then unlocks it through udisks and formats it with udisks (exFAT or ext4). Discards are disabled, so the container never reveals which parts hold data.

## Requirements

* Linux with udisks2 2.8 or newer, running (every desktop distribution ships it), and the kernel modules `loop` and `dm_crypt`.
* udisks must be told to try VeraCrypt: it does so on devices with unknown content only when `/etc/udisks2/tcrypt.conf` exists. Distributions do not ship that file, so create it once (it can stay empty):

  ```sh
  sudo touch /etc/udisks2/tcrypt.conf
  ```

  `ykvera-linux status` shows whether it is there. Without it, mount stops with "udisks did not offer to unlock this file".
* For exFAT volumes: `exfatprogs` (`mkfs.exfat`), to create them.
* A YubiKey with the OTP application enabled and an HMAC-SHA1 secret in slot 1 or 2. Program a second key with the same secret as a backup.
* The udev rule [70-ykvera-yubikey.rules](70-ykvera-yubikey.rules), installed once: Linux gives the OTP interface to root only by default.

  ```sh
  sudo install -m 644 platform/linux/70-ykvera-yubikey.rules /etc/udev/rules.d/
  sudo udevadm control --reload && sudo udevadm trigger
  ```

  Then unplug and replug the YubiKey. `ykvera-linux hid-diagnose` shows whether the interface opens.

To build: Go 1.27.1 or newer. No cgo, no C libraries.

## Build and test

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/ykvera-linux ./cmd/ykvera-linux
go test ./cmd/ykvera-linux ./internal/vc ./internal/yk ./internal/udisks ./internal/linuxmount ./internal/winmount
```

## Usage

```sh
ykvera-linux create -size 2G -fs exfat ~/secret.hc
ykvera-linux mount ~/secret.hc                 # prints the mount point
ykvera-linux list
ykvera-linux unmount ~/secret.hc               # or the mount point, or /dev/dm-N
ykvera-linux mount -no-yubikey ~/stock.hc      # stock VeraCrypt or TrueCrypt volume
ykvera-linux change-password -no-yubikey ~/stock.hc   # adopt it: from now on the YubiKey opens it
```

`ykvera-linux help` lists every flag. If files are open, `unmount` names the processes that hold them; `-force` unmounts anyway.

## For maintainers

### Branch policy

As for Windows: Linux code stays in Linux-only paths, so `main` and `ykVera-win` can be merged in without conflicts.

* `cmd/ykvera-linux/`
* `internal/linuxmount/`, `internal/udisks/`, `internal/yk/hid_linux*.go`
* `platform/linux/`

Shared files changed by the branch: `go.mod`/`go.sum` (`github.com/godbus/dbus/v5`, pure Go), `internal/yk/hid_other.go` (build tag).

### Architecture

* `internal/yk/hid_linux.go`: hidraw transport in pure Go. Finds the OTP interface in sysfs (vendor 0x1050, top-level usage Generic Desktop / Keyboard in the report descriptor) and uses the `HIDIOCSFEATURE` and `HIDIOCGFEATURE` ioctls.
* `internal/udisks`: the udisks2 D-Bus calls ykVera needs (loop setup with a passed file descriptor, unlock, lock, format, mount, unmount, object list).
* `internal/linuxmount`: password resolution, header checks in Go, mount and unmount through a `Backend` interface (udisks, or a fake in tests), processes holding a mount point.
* The YubiKey unlocker and the typed-password helpers come from `internal/winmount`, whose files used here have no Windows code.

### Integration tests (Docker)

```sh
python3 platform/linux/test/run.py            # -run REGEXP for a subset
```

The script builds the tests of `internal/linuxmount` with the `integration` tag and runs them in a privileged Debian container with udisks2, udev and a system bus (`platform/linux/test/`). The container shares the host kernel: it loads `dm_crypt` from the host's `/lib/modules` and uses the host's loop and dm devices. Every test removes what it set up, also when it fails. It runs as root, which udisks always authorizes.

Covered, against the real udisks2 2.10 and dm-crypt:

* create (container in Go, ext4 and exFAT format through udisks), mount, write, unmount, remount read-only and read back;
* the filesystem written by dm-crypt decrypts in Go: the kernel and `internal/vc` agree on XTS and the data unit numbering;
* v1 to v2 password update, then mount with the v2 password;
* wrong password: stopped in Go for the YubiKey path, recognised in the cryptsetup message for a typed one;
* VeraCrypt and TrueCrypt volumes from the cryptsetup test suite (FAT inside);
* non-default PIM;
* unmount with a process inside the volume: refused, the process named, nothing torn down;
* a second mount of an open file is refused.

Skipped where the kernel lacks them (the WSL2 kernel does): Serpent, Twofish, mounting exFAT.

Found by these tests:

* udisks offers VeraCrypt unlock only when `/etc/udisks2/tcrypt.conf` exists.
* Loop autoclear must stay off: the kernel detaches the loop device during Lock, and `Loop.Delete` on the vanished object crashes udisksd 2.10.1.

### Still to verify on a real desktop

* polkit as a normal user in the active session (the container runs as root).
* The YubiKey over hidraw with the udev rule (the tests use a fixed response).
* A desktop that auto-mounts the unlocked device before ykVera does (handled as "already mounted").
* Serpent, Twofish and exFAT mounts on a distribution kernel.

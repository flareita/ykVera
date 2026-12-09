# ykVera for Linux

ykVera for Linux creates and mounts VeraCrypt volumes that are unlocked with a YubiKey (HMAC-SHA1 challenge-response) instead of a typed password.

The volumes are ordinary VeraCrypt volumes, the same as on macOS and Windows: a volume created on one system opens on the others with the same YubiKey. Stock VeraCrypt and TrueCrypt volumes can also be opened with their password, without a YubiKey.

This is the `ykVera-linux` branch, started from `ykVera-win`. The macOS app and its documentation are in the root [README](../../README.md), the Windows port in [platform/windows](../windows/README.md).

For daily use, the GNOME app `ykVera` is the easiest way in (see [The GNOME app](#the-gnome-app)); `ykvera-linux` is the command line tool.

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
* Ejecting a volume in the file manager closes it, as on macOS. The desktop sees only the unlocked filesystem, because `90-ykvera-loop.rules` hides the loop device from it, so its Eject only unmounts. Each mount therefore starts a small detached process (`ykVera __watch` or `ykvera-linux __watch`). It follows the volume through udisks signals and, once the filesystem is unmounted, locks the volume, detaches the loop device and exits. It keeps working after the app or the command has exited.
* Create writes the volume in Go, then unlocks it through udisks and formats it with udisks (exFAT or ext4). Discards are disabled, so the container never reveals which parts hold data.

## Requirements

* Linux with udisks2 2.8 or newer, running (every desktop distribution ships it), and the kernel modules `loop` and `dm_crypt`.
* udisks must be told to try VeraCrypt: it does so on devices with unknown content only when `/etc/udisks2/tcrypt.conf` exists. Distributions do not ship that file, so create it once (it can stay empty):

  ```sh
  sudo touch /etc/udisks2/tcrypt.conf
  ```

  udisksd reads the file only when it starts: restart it, or the computer, after creating the file.

  ```sh
  sudo systemctl restart udisks2
  ```

  `ykvera-linux status` shows whether the file is there. Without it, mount stops with "udisks did not offer to unlock this file".
* The udev rule [90-ykvera-loop.rules](90-ykvera-loop.rules), installed once. With `tcrypt.conf`, the desktop's automounter (gvfs in GNOME, MATE, Cinnamon and Xfce) sees the volume's loop device as a VeraCrypt volume and asks for its password while ykVera unlocks it, so one of the two unlocks fails. The rule hides loop devices of unknown content from the file manager. udisks still unlocks them for ykVera, and the unlocked volume shows as usual.

  ```sh
  sudo install -m 644 platform/linux/90-ykvera-loop.rules /etc/udev/rules.d/
  sudo udevadm control --reload
  ```
* For exFAT volumes: `exfatprogs` (`mkfs.exfat`), to create them.
* A YubiKey with the OTP application enabled and an HMAC-SHA1 secret in slot 1 or 2. Program a second key with the same secret as a backup.
* The udev rule [70-ykvera-yubikey.rules](70-ykvera-yubikey.rules), installed once: Linux gives the OTP interface to root only by default.

  ```sh
  sudo install -m 644 platform/linux/70-ykvera-yubikey.rules /etc/udev/rules.d/
  sudo udevadm control --reload && sudo udevadm trigger
  ```

  Then unplug and replug the YubiKey. `ykvera-linux hid-diagnose` shows whether the interface opens.

The app needs GTK 4.12 and libadwaita 1.5 or newer: Ubuntu 24.04, Debian 13, Fedora 40 and later. The command line tool needs no library.

To build: Go 1.27.1 or newer, Python 3, and Docker for the app (it uses GTK through cgo and builds in a Debian 13 container, so no GTK development packages are needed here).

## Build and test

```sh
python3 scripts/build-linux.py               # dist/linux: ykVera, ykvera-linux, icons, desktop entry, install.sh
python3 scripts/build-linux.py --cli-only    # only ykvera-linux, no Docker
go test ./cmd/ykvera-linux ./internal/vc ./internal/yk ./internal/udisks ./internal/linuxmount ./internal/winmount
```

The first app build compiles the GTK bindings and takes about 15 minutes; Go's build cache stays in the Docker volume `ykvera-gtk-cache`, so later builds take seconds.

## Install

```sh
sh dist/linux/install.sh                     # for you, in ~/.local
sudo PREFIX=/usr/local sh dist/linux/install.sh   # for every user
```

It installs both programs, the icon, the desktop entry and a MIME type for `.hc`, `.tc` and `.vc` files, so the file manager offers ykVera under **Open With**. Then open ykVera and use **Setup…** for the two system settings: VeraCrypt support (`tcrypt.conf` and the automount rule) and the YubiKey udev rule. Each asks for the administrator password once.

## The GNOME app

`ykVera` is a GTK4 and libadwaita app with the layout of the macOS app: the YubiKey state in the title bar, a status line, **Create…**, **Mount…**, **Change password…** and **Setup…**, the mounted volumes and a log. It calls the Go packages directly, as the Windows app does: there is no helper process.

* A banner names the first thing that stops ykVera (udisks missing, VeraCrypt support off, no permission for the YubiKey) and opens Setup.
* **Setup…** shows udisks2, VeraCrypt support, the udev rule and the YubiKey, with **Enable** and **Install** buttons that run `pkexec`, and a YubiKey test.
* **Mount…** can use a typed VeraCrypt password instead of the YubiKey (stock VeraCrypt and TrueCrypt volumes, recovery); the switch is off every time the dialog opens.
* **Create…** stays disabled until the two passphrases match; exFAT (Linux, macOS, Windows) or ext4.
* **Change password…** chooses the current and the new access, YubiKey or VeraCrypt password; releasing a volume from the YubiKey needs an explicit switch.
* Each mounted volume has **Open in Files** and **Unmount**. If files are open, ykVera names the programs and offers **Force Unmount**.
* Drag a volume onto the window, or choose ykVera under **Open With**, to open the Mount dialog with the path filled in.
* The log is also written to `~/.local/state/ykVera/ykVera.log`.
* Light and dark style and the accent colour follow the desktop.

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
* `platform/linux/gui/` (a separate Go module, as the Windows GUI: GTK never enters the root `go.mod`)
* `scripts/build-linux.py`
* `internal/linuxmount/`, `internal/udisks/`, `internal/yk/hid_linux*.go`
* `platform/linux/`

Shared files changed by the branch: `go.mod`/`go.sum` (`github.com/godbus/dbus/v5`, pure Go), `internal/yk/hid_other.go` (build tag).

### Architecture

* `platform/linux/gui/`: the GNOME app, GTK4 + libadwaita through `github.com/diamondburned/gotk4` and `gotk4-adwaita`. The bindings are pinned to the release generated for libadwaita 1.5: each binding registers every type it knows when the program starts, so bindings for a newer libadwaita would not start on Ubuntu 24.04 or Debian 13.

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

### GUI smoke test (Docker)

```sh
python3 platform/linux/test/gui/run.py
```

It runs `dist/linux/ykVera` on a virtual display (Xvfb) in the udisks container, mounts a stock VeraCrypt volume from the Mount dialog with `xdotool`, unmounts it from the volume list, checks the app's log and that no loop device is left, and saves screenshots to `dist/linux-test/shots`.

### Still to verify on a real desktop

* polkit as a normal user in the active session (the container runs as root).
* The YubiKey over hidraw with the udev rule (the tests use a fixed response).
* A desktop that auto-mounts the unlocked device before ykVera does (handled as "already mounted").

Found on Linux Mint MATE:

* udisksd does not see a `tcrypt.conf` created after it started: mount fails until udisks2 or the computer restarts.
* Without `90-ykvera-loop.rules`, gvfs asks for the password and PIM of every volume ykVera sets up, and races its unlock.
* With the rule, Eject in the file manager unmounts the filesystem but leaves the volume unlocked and its loop device attached, hence the watcher.
* Serpent, Twofish and exFAT mounts on a distribution kernel.
* The app on Wayland, with a polkit agent for Setup's **Enable** and **Install**, and the file chooser portal.

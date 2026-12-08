// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

//go:build linux

package yk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	yubicoVID = 0x1050

	// The OTP application is exposed as a HID keyboard; challenge-response
	// uses feature reports on that interface.
	usagePageGenericDesktop = 0x01
	usageKeyboard           = 0x06

	sysHidraw = "/sys/class/hidraw"
)

// UdevRuleHint explains the one-time setup that lets a desktop user open the
// YubiKey OTP interface. Without it the hidraw node belongs to root.
const UdevRuleHint = `Linux gives the YubiKey's OTP interface to root only by default.
Install the udev rule shipped with ykVera (platform/linux/70-ykvera-yubikey.rules,
or Yubico's 69-yubikey.rules) once:
  sudo install -m 644 70-ykvera-yubikey.rules /etc/udev/rules.d/
  sudo udevadm control --reload && sudo udevadm trigger
then unplug and replug the YubiKey.`

// UdevRuleName and UdevRule are the rule in platform/linux, for installers and
// the GUI's setup dialog (a test keeps the two copies equal).
const UdevRuleName = "70-ykvera-yubikey.rules"

const UdevRule = `# ykVera: let the user of the active local session use the YubiKey's HID
# interfaces, including the OTP keyboard interface that HMAC-SHA1
# challenge-response needs. Without it, /dev/hidrawN of that interface
# belongs to root. systemd's uaccess tag grants access only while the user
# sits at the machine, as for sound cards and webcams.
ACTION=="add|change", SUBSYSTEM=="hidraw", ATTRS{idVendor}=="1050", TAG+="uaccess"
`

// ErrNoPermission is returned by Status when a YubiKey is connected but its
// OTP interface cannot be opened: the udev rule is missing.
var ErrNoPermission = errors.New("yk: no permission to open the YubiKey")

// Status reports whether exactly one YubiKey OTP interface can be opened:
// nil, ErrNoKey, ErrNoPermission or another error. It opens the device and
// closes it again without talking to the key.
func Status() error {
	t, err := openOTP()
	if err != nil {
		return err
	}
	t.close()
	return nil
}

// hidrawDevice is one /dev/hidrawN node.
type hidrawDevice struct {
	node      string // /dev/hidrawN
	vendor    uint16
	product   uint16
	name      string
	usagePage uint16
	usage     uint16
}

func (d hidrawDevice) isOTP() bool {
	return d.vendor == yubicoVID && d.usagePage == usagePageGenericDesktop && d.usage == usageKeyboard
}

// enumerateHidraw lists the hidraw devices described in sysfs. Devices whose
// sysfs entries cannot be read are skipped.
func enumerateHidraw(sysRoot string) ([]hidrawDevice, error) {
	entries, err := os.ReadDir(sysRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []hidrawDevice
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hidraw") {
			continue
		}
		dir := filepath.Join(sysRoot, e.Name(), "device")
		uevent, err := os.ReadFile(filepath.Join(dir, "uevent"))
		if err != nil {
			continue
		}
		vendor, product, name, ok := parseUevent(string(uevent))
		if !ok {
			continue
		}
		d := hidrawDevice{node: "/dev/" + e.Name(), vendor: vendor, product: product, name: name}
		if desc, err := os.ReadFile(filepath.Join(dir, "report_descriptor")); err == nil {
			d.usagePage, d.usage = topLevelUsage(desc)
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].node < out[j].node })
	return out, nil
}

// parseUevent reads HID_ID=bus:vendor:product and HID_NAME from a HID
// device's uevent file.
func parseUevent(s string) (vendor, product uint16, name string, ok bool) {
	for _, line := range strings.Split(s, "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found {
			continue
		}
		switch key {
		case "HID_ID":
			parts := strings.Split(value, ":")
			if len(parts) != 3 {
				return 0, 0, "", false
			}
			v, err1 := strconv.ParseUint(parts[1], 16, 32)
			p, err2 := strconv.ParseUint(parts[2], 16, 32)
			if err1 != nil || err2 != nil {
				return 0, 0, "", false
			}
			vendor, product, ok = uint16(v), uint16(p), true
		case "HID_NAME":
			name = value
		}
	}
	return vendor, product, name, ok
}

// topLevelUsage returns the usage page and usage of the first top-level
// collection in a HID report descriptor, as hidapi does.
func topLevelUsage(desc []byte) (page, usage uint16) {
	for i := 0; i < len(desc); {
		prefix := desc[i]
		if prefix == 0xfe { // long item: prefix, size, tag, data
			if i+1 >= len(desc) {
				return page, usage
			}
			i += 3 + int(desc[i+1])
			continue
		}
		size := int(prefix & 0x03)
		if size == 3 {
			size = 4
		}
		if i+1+size > len(desc) {
			return page, usage
		}
		var value uint32
		for k := 0; k < size; k++ {
			value |= uint32(desc[i+1+k]) << (8 * k)
		}
		itemType := (prefix >> 2) & 0x03
		tag := prefix >> 4
		switch {
		case itemType == 1 && tag == 0x0: // global Usage Page
			page = uint16(value)
		case itemType == 2 && tag == 0x0: // local Usage
			if size == 4 { // extended usage: page in the high half
				page, usage = uint16(value>>16), uint16(value)
			} else {
				usage = uint16(value)
			}
		case itemType == 0 && tag == 0xa: // main Collection
			return page, usage
		}
		i += 1 + size
	}
	return page, usage
}

// hidraw ioctls from <linux/hidraw.h>: _IOC(_IOC_WRITE|_IOC_READ, 'H', nr, len).
func hidiocFeature(nr uintptr, length int) uintptr {
	const iocRW = 3
	return iocRW<<30 | uintptr(length)<<16 | uintptr('H')<<8 | nr
}

const (
	hidiocSFeatureNr = 0x06
	hidiocGFeatureNr = 0x07
)

type hidTransport struct{ fd int }

func openOTP() (*hidTransport, error) {
	devs, err := enumerateHidraw(sysHidraw)
	if err != nil {
		return nil, fmt.Errorf("yk: list HID devices: %w", err)
	}
	var otp []hidrawDevice
	for _, d := range devs {
		if d.isOTP() {
			otp = append(otp, d)
		}
	}
	switch len(otp) {
	case 0:
		return nil, ErrNoKey
	case 1:
	default:
		return nil, errors.New("yk: more than one YubiKey connected; plug in only the one to use")
	}
	fd, err := unix.Open(otp[0].node, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ykOpenError(otp[0].node, err)
	}
	return &hidTransport{fd: fd}, nil
}

// ykOpenError turns a permission failure into the udev setup instructions.
func ykOpenError(node string, err error) error {
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
		return fmt.Errorf("%w (%s).\n%s", ErrNoPermission, node, UdevRuleHint)
	}
	return fmt.Errorf("yk: open YubiKey %s: %w", node, err)
}

func (t *hidTransport) ioctl(nr uintptr, buf []byte) (int, error) {
	n, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(t.fd), hidiocFeature(nr, len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if errno != 0 {
		return 0, errno
	}
	return int(n), nil
}

func (t *hidTransport) getFeature() ([reportSize]byte, error) {
	var out [reportSize]byte
	buf := make([]byte, reportSize+1) // buf[0] = report ID 0
	n, err := t.ioctl(hidiocGFeatureNr, buf)
	if err != nil {
		return out, fmt.Errorf("yk: get feature report: %w", err)
	}
	// The kernel returns the report ID byte plus the data when the ID is 0.
	if n < reportSize {
		return out, fmt.Errorf("yk: short feature report (%d bytes)", n)
	}
	copy(out[:], buf[1:])
	return out, nil
}

func (t *hidTransport) setFeature(r [reportSize]byte) error {
	buf := append([]byte{0}, r[:]...)
	if _, err := t.ioctl(hidiocSFeatureNr, buf); err != nil {
		return fmt.Errorf("yk: set feature report: %w", err)
	}
	return nil
}

func (t *hidTransport) close() { unix.Close(t.fd) }

// Diagnose describes the hidraw devices and whether the YubiKey OTP interface
// can be opened, for hid-diagnose.
func Diagnose() string {
	var b strings.Builder
	devs, err := enumerateHidraw(sysHidraw)
	if err != nil {
		fmt.Fprintf(&b, "list %s: %v\n", sysHidraw, err)
		return b.String()
	}
	if len(devs) == 0 {
		b.WriteString("no hidraw devices found\n")
	}
	found := false
	for _, d := range devs {
		tag := ""
		if d.isOTP() {
			tag = "  <- YubiKey OTP"
			found = true
		}
		fmt.Fprintf(&b, "%s  %04x:%04x  usage %04x:%04x  %s%s\n", d.node, d.vendor, d.product, d.usagePage, d.usage, d.name, tag)
		if d.isOTP() {
			fd, err := unix.Open(d.node, unix.O_RDWR|unix.O_CLOEXEC, 0)
			if err != nil {
				fmt.Fprintf(&b, "    open: %v\n", err)
			} else {
				unix.Close(fd)
				b.WriteString("    open: ok\n")
			}
		}
	}
	if !found {
		b.WriteString("no YubiKey OTP interface: plug in the key and check that the OTP application is enabled\n")
	}
	return b.String()
}

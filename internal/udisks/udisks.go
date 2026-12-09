// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Package udisks is a small client for the udisks2 D-Bus service: loop
// devices, VeraCrypt (TCRYPT) unlock through dm-crypt, format and mount. It
// only wraps what ykVera needs.
//
// udisks2 runs as root and asks polkit before each action. Its default
// policy lets the user of the active local session set up loop devices for
// files they can open, unlock and format those devices and mount them,
// without a password.
package udisks

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	busName      = "org.freedesktop.UDisks2"
	managerPath  = dbus.ObjectPath("/org/freedesktop/UDisks2/Manager")
	objectPrefix = "/org/freedesktop/UDisks2"

	ifaceManager    = busName + ".Manager"
	ifaceBlock      = busName + ".Block"
	ifaceLoop       = busName + ".Loop"
	ifaceEncrypted  = busName + ".Encrypted"
	ifaceFilesystem = busName + ".Filesystem"
	ifaceObjManager = "org.freedesktop.DBus.ObjectManager"
	ifaceProperties = "org.freedesktop.DBus.Properties"

	errPrefix = busName + ".Error."
)

// Errors that callers act on. Other udisks errors are returned as *Error.
var (
	ErrNotAuthorized  = errors.New("udisks: not authorized (polkit refused the action; ykVera must run in the active local session)")
	ErrDeviceBusy     = errors.New("udisks: device is busy (files are open)")
	ErrAlreadyMounted = errors.New("udisks: already mounted")
	ErrNotMounted     = errors.New("udisks: not mounted")
	ErrUnavailable    = errors.New("udisks: the udisks2 service is not available (install udisks2, or use a desktop session where it runs)")
)

// Error is a udisks failure that has no sentinel above.
type Error struct {
	Name    string // D-Bus error name
	Message string
}

func (e *Error) Error() string { return "udisks: " + e.Message }

// wrap maps a D-Bus error to the sentinels above.
func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	var de dbus.Error
	if !errors.As(err, &de) {
		var pde *dbus.Error
		if errors.As(err, &pde) {
			de = *pde
		} else {
			return fmt.Errorf("udisks: %s: %w", op, err)
		}
	}
	msg := ""
	if len(de.Body) > 0 {
		if s, ok := de.Body[0].(string); ok {
			msg = s
		}
	}
	switch {
	case strings.HasPrefix(de.Name, errPrefix+"NotAuthorized"):
		return fmt.Errorf("%w: %s", ErrNotAuthorized, msg)
	case de.Name == errPrefix+"DeviceBusy":
		return fmt.Errorf("%w: %s", ErrDeviceBusy, msg)
	case de.Name == errPrefix+"AlreadyMounted":
		return fmt.Errorf("%w: %s", ErrAlreadyMounted, msg)
	case de.Name == errPrefix+"NotMounted":
		return fmt.Errorf("%w: %s", ErrNotMounted, msg)
	case de.Name == "org.freedesktop.DBus.Error.ServiceUnknown",
		de.Name == "org.freedesktop.DBus.Error.NameHasNoOwner":
		return ErrUnavailable
	}
	if msg == "" {
		msg = de.Name
	}
	return &Error{Name: de.Name, Message: op + ": " + msg}
}

// Client is a connection to udisks2 on the system bus.
type Client struct {
	conn    *dbus.Conn
	version string
}

// Connect opens a private system bus connection and checks that udisks2
// answers.
func Connect() (*Client, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("%w: system bus: %v", ErrUnavailable, err)
	}
	c := &Client{conn: conn}
	v, err := c.conn.Object(busName, managerPath).GetProperty(ifaceManager + ".Version")
	if err != nil {
		conn.Close()
		if werr := wrap("version", err); errors.Is(werr, ErrUnavailable) {
			return nil, ErrUnavailable
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	c.version, _ = v.Value().(string)
	return c, nil
}

// Changes delivers a value, coalesced, whenever udisks sends a signal: an
// object added or removed, or a property changed. stop ends it.
func (c *Client) Changes() (changes <-chan struct{}, stop func(), err error) {
	if err := c.conn.AddMatchSignal(dbus.WithMatchSender(busName)); err != nil {
		return nil, nil, wrap("watch", err)
	}
	sig := make(chan *dbus.Signal, 64)
	c.conn.Signal(sig)
	out := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-sig:
				select {
				case out <- struct{}{}:
				default:
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return out, func() {
		once.Do(func() {
			c.conn.RemoveSignal(sig)
			close(done)
		})
	}, nil
}

// Close closes the bus connection.
func (c *Client) Close() error { return c.conn.Close() }

// Version is the udisks2 daemon version.
func (c *Client) Version() string { return c.version }

func (c *Client) obj(path dbus.ObjectPath) dbus.BusObject { return c.conn.Object(busName, path) }

// noOptions is the empty a{sv} most methods take.
func noOptions() map[string]dbus.Variant { return map[string]dbus.Variant{} }

// LoopSetup opens path and asks udisks for a loop device backed by it. The
// file is opened by this process and passed as a descriptor, so udisks never
// needs access to the path itself. It returns the loop block object.
func (c *Client) LoopSetup(path string, readOnly bool) (dbus.ObjectPath, error) {
	flag := os.O_RDWR
	if readOnly {
		flag = os.O_RDONLY
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opts := map[string]dbus.Variant{
		"read-only":    dbus.MakeVariant(readOnly),
		"no-part-scan": dbus.MakeVariant(true),
	}
	var loop dbus.ObjectPath
	err = c.obj(managerPath).Call(ifaceManager+".LoopSetup", 0, dbus.UnixFD(f.Fd()), opts).Store(&loop)
	if err != nil {
		return "", wrap("loop setup", err)
	}
	return loop, nil
}

// LoopDelete detaches a loop device.
func (c *Client) LoopDelete(loop dbus.ObjectPath) error {
	return wrap("loop delete", c.obj(loop).Call(ifaceLoop+".Delete", 0, noOptions()).Err)
}

// SetAutoclear makes the kernel detach the loop device once nothing uses it.
func (c *Client) SetAutoclear(loop dbus.ObjectPath, on bool) error {
	return wrap("set autoclear", c.obj(loop).Call(ifaceLoop+".SetAutoclear", 0, on, noOptions()).Err)
}

// UnlockOptions are the VeraCrypt options of Unlock.
type UnlockOptions struct {
	PIM      int
	ReadOnly bool
}

// Unlock opens a VeraCrypt or TrueCrypt volume on block with dm-crypt and
// returns the cleartext block object.
func (c *Client) Unlock(block dbus.ObjectPath, password []byte, opt UnlockOptions) (dbus.ObjectPath, error) {
	opts := map[string]dbus.Variant{}
	if opt.PIM > 0 {
		opts["pim"] = dbus.MakeVariant(uint32(opt.PIM))
	}
	if opt.ReadOnly {
		opts["read-only"] = dbus.MakeVariant(true)
	}
	var cleartext dbus.ObjectPath
	err := c.obj(block).Call(ifaceEncrypted+".Unlock", 0, string(password), opts).Store(&cleartext)
	if err != nil {
		return "", wrap("unlock", err)
	}
	return cleartext, nil
}

// Lock removes the dm-crypt mapping of an unlocked block.
func (c *Client) Lock(block dbus.ObjectPath) error {
	return wrap("lock", c.obj(block).Call(ifaceEncrypted+".Lock", 0, noOptions()).Err)
}

// FormatOptions control Format.
type FormatOptions struct {
	Label string
	// TakeOwnership gives the root directory of a new ext4 filesystem to the
	// caller; exFAT has no owners and ignores it.
	TakeOwnership bool
}

// Format creates a filesystem (such as "exfat" or "ext4") on block and waits
// until it is done. Discards are disabled: on a file-backed volume they would
// punch holes in the container and show which parts hold data.
func (c *Client) Format(block dbus.ObjectPath, fsType string, opt FormatOptions) error {
	opts := map[string]dbus.Variant{
		"no-discard":     dbus.MakeVariant(true),
		"take-ownership": dbus.MakeVariant(opt.TakeOwnership),
	}
	if opt.Label != "" {
		opts["label"] = dbus.MakeVariant(opt.Label)
	}
	return wrap("format", c.obj(block).Call(ifaceBlock+".Format", 0, fsType, opts).Err)
}

// Mount mounts the filesystem on block where udisks chooses
// (/media/$USER/<label> or /run/media/$USER/<label>) and returns the path.
// If the desktop mounted it first, the existing mount point is returned.
func (c *Client) Mount(block dbus.ObjectPath, readOnly bool) (string, error) {
	opts := map[string]dbus.Variant{}
	if readOnly {
		opts["options"] = dbus.MakeVariant("ro")
	}
	var path string
	err := c.obj(block).Call(ifaceFilesystem+".Mount", 0, opts).Store(&path)
	if err == nil {
		return path, nil
	}
	err = wrap("mount", err)
	if errors.Is(err, ErrAlreadyMounted) {
		if mps, perr := c.mountPoints(block); perr == nil && len(mps) > 0 {
			return mps[0], nil
		}
	}
	return "", err
}

// Unmount unmounts the filesystem on block. force detaches it lazily even if
// files are open.
func (c *Client) Unmount(block dbus.ObjectPath, force bool) error {
	opts := map[string]dbus.Variant{}
	if force {
		opts["force"] = dbus.MakeVariant(true)
	}
	return wrap("unmount", c.obj(block).Call(ifaceFilesystem+".Unmount", 0, opts).Err)
}

func (c *Client) mountPoints(block dbus.ObjectPath) ([]string, error) {
	v, err := c.obj(block).GetProperty(ifaceFilesystem + ".MountPoints")
	if err != nil {
		return nil, wrap("mount points", err)
	}
	raw, _ := v.Value().([][]byte)
	return byteStrings(raw), nil
}

// objects is the udisks object tree: path -> interface -> property -> value.
type objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (c *Client) objects() (objects, error) {
	var objs objects
	err := c.obj(objectPrefix).Call(ifaceObjManager+".GetManagedObjects", 0).Store(&objs)
	if err != nil {
		return nil, wrap("list objects", err)
	}
	return objs, nil
}

// WaitInterface waits until the object at path exposes iface: udisks adds
// interfaces once udev has probed a new device.
func (c *Client) WaitInterface(path dbus.ObjectPath, iface string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		objs, err := c.objects()
		if err != nil {
			return err
		}
		if _, ok := objs[path][iface]; ok {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("udisks: %s did not get %s within %s", path, iface, timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Interface names for WaitInterface.
const (
	Encrypted  = ifaceEncrypted
	Filesystem = ifaceFilesystem
)

// Volume is a loop device and, when unlocked, its cleartext device.
type Volume struct {
	Loop        dbus.ObjectPath
	LoopDevice  string // /dev/loopN
	BackingFile string
	SetupByUID  uint32
	ReadOnly    bool

	Cleartext       dbus.ObjectPath // "" while locked
	CleartextDevice string          // /dev/dm-N
	IDType          string          // filesystem type on the cleartext device
	IDLabel         string
	MountPoints     []string
}

// Volumes lists the loop devices that udisks knows, with their cleartext
// devices. Loop devices without a backing file are skipped.
func (c *Client) Volumes() ([]Volume, error) {
	objs, err := c.objects()
	if err != nil {
		return nil, err
	}
	return volumesFrom(objs), nil
}

func volumesFrom(objs objects) []Volume {
	byLoop := map[dbus.ObjectPath]*Volume{}
	for path, ifaces := range objs {
		loop, ok := ifaces[ifaceLoop]
		if !ok {
			continue
		}
		v := &Volume{
			Loop:        path,
			BackingFile: byteString(prop[[]byte](loop, "BackingFile")),
			SetupByUID:  prop[uint32](loop, "SetupByUID"),
		}
		if v.BackingFile == "" {
			continue
		}
		if block, ok := ifaces[ifaceBlock]; ok {
			v.LoopDevice = byteString(prop[[]byte](block, "Device"))
			v.ReadOnly = prop[bool](block, "ReadOnly")
		}
		byLoop[path] = v
	}
	for path, ifaces := range objs {
		block, ok := ifaces[ifaceBlock]
		if !ok {
			continue
		}
		backing := prop[dbus.ObjectPath](block, "CryptoBackingDevice")
		v, ok := byLoop[backing]
		if !ok || backing == "/" {
			continue
		}
		v.Cleartext = path
		v.CleartextDevice = byteString(prop[[]byte](block, "Device"))
		v.IDType = prop[string](block, "IdType")
		v.IDLabel = prop[string](block, "IdLabel")
		if fs, ok := ifaces[ifaceFilesystem]; ok {
			v.MountPoints = byteStrings(prop[[][]byte](fs, "MountPoints"))
		}
	}
	out := make([]Volume, 0, len(byLoop))
	for _, v := range byLoop {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LoopDevice < out[j].LoopDevice })
	return out
}

func prop[T any](props map[string]dbus.Variant, name string) T {
	var zero T
	v, ok := props[name]
	if !ok {
		return zero
	}
	t, _ := v.Value().(T)
	return t
}

// byteString decodes a udisks bytestring (ay, NUL-terminated).
func byteString(b []byte) string {
	return strings.TrimRight(string(b), "\x00")
}

func byteStrings(raw [][]byte) []string {
	var out []string
	for _, b := range raw {
		if s := byteString(b); s != "" {
			out = append(out, s)
		}
	}
	return out
}

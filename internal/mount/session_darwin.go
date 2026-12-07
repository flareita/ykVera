// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// The FUSE mount options follow VeraCrypt, see THIRD_PARTY_NOTICES.md.

//go:build darwin

package mount

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/winfsp/cgofuse/fuse"

	"ykvera/internal/vc"
)

const imageName = "volume.img"

// imageFS is a one-file FUSE filesystem: /volume.img is the decrypted data
// area of the volume. hdiutil attaches it as a raw disk image, the way
// VeraCrypt itself works on macOS.
type imageFS struct {
	fuse.FileSystemBase
	vol      *vc.Volume
	uid, gid uint32
	ready    chan struct{}
	sig      chan os.Signal
}

func (f *imageFS) Init() {
	// cgofuse subscribes to SIGINT/SIGTERM right before calling Init, and on
	// either it force-unmounts the FUSE filesystem. That would pull the backing
	// file out from under the attached disk image, so take the signals back:
	// Reset drops every subscription, then we subscribe ourselves and detach the
	// image before unmounting FUSE.
	signal.Reset(syscall.SIGINT, syscall.SIGTERM)
	signal.Notify(f.sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	close(f.ready)
}

func (f *imageFS) Getattr(path string, st *fuse.Stat_t, fh uint64) int {
	st.Uid, st.Gid = f.uid, f.gid
	switch path {
	case "/":
		st.Mode = fuse.S_IFDIR | 0o700
		st.Nlink = 2
	case "/" + imageName:
		mode := uint32(0o600)
		if f.vol.ReadOnly() {
			mode = 0o400
		}
		st.Mode = fuse.S_IFREG | mode
		st.Nlink = 1
		st.Size = f.vol.Size()
		st.Blksize = vc.SectorSize
		st.Blocks = f.vol.Size() / 512
	default:
		return -fuse.ENOENT
	}
	return 0
}

func (f *imageFS) Readdir(path string, fill func(string, *fuse.Stat_t, int64) bool, ofst int64, fh uint64) int {
	if path != "/" {
		return -fuse.ENOENT
	}
	fill(".", nil, 0)
	fill("..", nil, 0)
	fill(imageName, nil, 0)
	return 0
}

func (f *imageFS) Open(path string, flags int) (int, uint64) {
	if path != "/"+imageName {
		return -fuse.ENOENT, ^uint64(0)
	}
	if f.vol.ReadOnly() && flags&(fuse.O_WRONLY|fuse.O_RDWR) != 0 {
		return -fuse.EROFS, ^uint64(0)
	}
	return 0, 0
}

func (f *imageFS) Read(path string, buff []byte, ofst int64, fh uint64) int {
	n, err := f.vol.ReadAt(buff, ofst)
	if err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, "ykvera: read:", err)
		return -fuse.EIO
	}
	return n
}

func (f *imageFS) Write(path string, buff []byte, ofst int64, fh uint64) int {
	if f.vol.ReadOnly() {
		return -fuse.EROFS
	}
	n, err := f.vol.WriteAt(buff, ofst)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ykvera: write:", err)
		return -fuse.EIO
	}
	return n
}

func (f *imageFS) Truncate(path string, size int64, fh uint64) int {
	if size == f.vol.Size() {
		return 0
	}
	return -fuse.EPERM
}

func (f *imageFS) Flush(path string, fh uint64) int { return f.sync() }
func (f *imageFS) Fsync(path string, datasync bool, fh uint64) int {
	return f.sync()
}

func (f *imageFS) sync() int {
	if f.vol.ReadOnly() {
		return 0
	}
	if err := f.vol.Sync(); err != nil {
		return -fuse.EIO
	}
	return 0
}

// fuseOptions mirrors what VeraCrypt passes on macOS. FUSE-T defaults to its
// NFS backend; a different backend can be selected with
// YKVERA_FUSE_OPTS="-o backend=smb" (its SMB backend needs Local Network
// permission on recent macOS versions).
func fuseOptions() []string {
	opts := []string{"-o", "noping_diskarb", "-o", "nobrowse"}
	if os.Geteuid() == 0 {
		opts = append(opts, "-o", "allow_other")
	}
	if extra := os.Getenv("YKVERA_FUSE_OPTS"); extra != "" {
		opts = append(opts, strings.Fields(extra)...)
	}
	return opts
}

const networkVolumesHint = `macOS may be blocking access to FUSE-T's network volume.
Grant "Network Volumes" to ykVera (or your terminal, when using the CLI) in System Settings > Privacy & Security > Files and Folders, then restart it.`

// fuseTHint explains the permission FUSE-T needs when mounting or reading the
// image fails. FUSE-T exposes the image as a network volume, and macOS gates
// access to it per user account (and per app). FUSE-T is linked statically, so
// it is always the FUSE implementation in use.
func fuseTHint() string {
	return "\n\nhint: " + networkVolumesHint
}

// hdiutilHint gives a useful hint for the two common hdiutil failures without
// blaming permissions for a filesystem problem (and vice versa).
func hdiutilHint(stderr string) string {
	lower := strings.ToLower(stderr)
	switch {
	case strings.Contains(lower, "no mountable file system") ||
		strings.Contains(lower, "nessun file system attivabile") ||
		strings.Contains(lower, "no file system"):
		return "\n\nhint: the volume unlocked, but macOS found no filesystem it can mount in it. " +
			"An existing VeraCrypt or TrueCrypt volume may hold a filesystem macOS does not mount (such as ext4), or NTFS, which macOS mounts read-only: try -ro. " +
			"A journaled HFS+ volume that was not unmounted cleanly mounts only read-write, so that macOS can replay its journal: try without -ro, on a copy of the file. " +
			"New volumes: create them with -fs exfat (or -fs hfs); APFS raw images need a partition map and may not mount."
	case strings.Contains(lower, "not permitted") ||
		strings.Contains(lower, "permission") ||
		strings.Contains(lower, "operazione non permessa") ||
		strings.Contains(lower, "permesso negato"):
		return fuseTHint()
	}
	return ""
}

// AttachOptions control how the decrypted image is attached.
type AttachOptions struct {
	NoMount    bool   // attach the device only (used for formatting)
	MountPoint string // optional; default is /Volumes/<label>
}

// Session is a volume being served over FUSE and attached with hdiutil.
type Session struct {
	vol       *vc.Volume
	host      *fuse.FileSystemHost
	fs        *imageFS
	fuseDir   string
	mountDone chan struct{} // closed when host.Mount returns
	mountErr  error         // valid once mountDone is closed
	Dev       string        // whole-disk device, e.g. /dev/disk5
	Entities  []Entity
}

// Start serves vol over FUSE and attaches it. On error, vol is left open.
func Start(vol *vc.Volume, opt AttachOptions) (*Session, error) {
	if err := installNFSServer(); err != nil {
		return nil, fmt.Errorf("install the FUSE-T mount program: %w", err)
	}
	dir, err := os.MkdirTemp("", "ykvera-fuse-")
	if err != nil {
		return nil, err
	}
	fs := &imageFS{
		vol: vol, uid: uint32(os.Getuid()), gid: uint32(os.Getgid()),
		ready: make(chan struct{}), sig: make(chan os.Signal, 1),
	}
	host := fuse.NewFileSystemHost(fs)
	host.SetDirectIO(true) // no kernel page cache between hdiutil and the volume
	s := &Session{vol: vol, host: host, fs: fs, fuseDir: dir, mountDone: make(chan struct{})}

	go func() {
		var err error
		defer func() {
			if r := recover(); r != nil { // cgofuse panics when no FUSE library is found
				err = fmt.Errorf("%v: FUSE-T failed to initialize", r)
			}
			s.mountErr = err
			close(s.mountDone)
		}()
		if !host.Mount(dir, fuseOptions()) {
			err = errors.New("FUSE mount failed (see messages above)" + fuseTHint())
		}
	}()

	select {
	case <-fs.ready:
	case <-s.mountDone:
		os.Remove(dir)
		if s.mountErr == nil {
			s.mountErr = errors.New("FUSE exited before it was ready")
		}
		return nil, s.mountErr
	case <-time.After(30 * time.Second):
		host.Unmount()
		return nil, errors.New("timed out waiting for the FUSE mount" + fuseTHint())
	}

	// cgofuse calls Init (and closes fs.ready) before FUSE-T's NFS/SMB backend
	// has finished mounting, so wait for the image before hdiutil opens it.
	if err := s.waitImage(15 * time.Second); err != nil {
		s.stopFUSE()
		return nil, err
	}

	if err := s.attach(opt); err != nil {
		s.stopFUSE()
		return nil, err
	}
	return s, nil
}

// waitImage waits until the FUSE filesystem actually serves volume.img.
func (s *Session) waitImage(timeout time.Duration) error {
	img := filepath.Join(s.fuseDir, imageName)
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(img); err == nil {
			return nil
		}
		select {
		case <-s.mountDone:
			if s.mountErr != nil {
				return s.mountErr
			}
			return errors.New("FUSE exited before the volume image became available")
		default:
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("FUSE mount did not expose %s within %s.\n%s\nFUSE-T log: ~/Library/Logs/fuse-t/fuse-t.log", imageName, timeout, networkVolumesHint)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *Session) attach(opt AttachOptions) error {
	args := []string{"attach", filepath.Join(s.fuseDir, imageName), "-plist", "-noautofsck",
		"-imagekey", "diskimage-class=CRawDiskImage"}
	switch {
	case opt.NoMount:
		args = append(args, "-nomount")
	case opt.MountPoint != "":
		args = append(args, "-mountpoint", opt.MountPoint)
	}
	if s.vol.ReadOnly() {
		args = append(args, "-readonly")
	}
	out, err := exec.Command("/usr/bin/hdiutil", args...).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			stderr := strings.TrimSpace(string(ee.Stderr))
			return fmt.Errorf("hdiutil attach: %v: %s%s", err, stderr, hdiutilHint(stderr))
		}
		return fmt.Errorf("hdiutil attach: %w", err)
	}
	es, err := parseEntities(out)
	if err != nil {
		return err
	}
	s.Entities, s.Dev = es, es[0].Dev
	return nil
}

// MountPoints lists where hdiutil mounted filesystems.
func (s *Session) MountPoints() []string {
	var m []string
	for _, e := range s.Entities {
		if e.MountPoint != "" {
			m = append(m, e.MountPoint)
		}
	}
	return m
}

// FuseDir is the private directory serving the decrypted image.
func (s *Session) FuseDir() string { return s.fuseDir }

// Signals delivers SIGINT/SIGTERM/SIGHUP once FUSE is up.
func (s *Session) Signals() <-chan os.Signal { return s.fs.sig }

// Attached reports whether the disk device still exists.
func (s *Session) Attached() bool {
	_, err := os.Stat(s.Dev)
	return err == nil
}

// Detach detaches the disk image (unmounting its filesystems).
func Detach(dev string, force bool) error {
	args := []string{"detach", dev}
	if force {
		args = append(args, "-force")
	}
	out, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("hdiutil detach %s: %v: %s", dev, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *Session) stopFUSE() error {
	s.host.Unmount()
	select {
	case <-s.mountDone:
	case <-time.After(30 * time.Second):
		return errors.New("FUSE did not shut down")
	}
	os.Remove(s.fuseDir)
	return s.mountErr
}

// Close detaches the image if still attached, stops FUSE and closes the volume.
// If the detach fails (volume busy) nothing is torn down and the error is returned.
func (s *Session) Close(force bool) error {
	if s.Attached() {
		if err := Detach(s.Dev, force); err != nil {
			return err
		}
	}
	ferr := s.stopFUSE()
	verr := s.vol.Close()
	if ferr != nil {
		return ferr
	}
	return verr
}

// Format runs newfs on an attached (NoMount) session.
func (s *Session) Format(fsType, label string) error {
	raw := strings.Replace(s.Dev, "/dev/disk", "/dev/rdisk", 1)
	var cmd *exec.Cmd
	switch fsType {
	case "apfs":
		cmd = exec.Command("/sbin/newfs_apfs", "-v", label, s.Dev)
	case "hfs":
		cmd = exec.Command("/sbin/newfs_hfs", "-J", "-v", label, raw)
	case "exfat":
		cmd = exec.Command("/sbin/newfs_exfat", "-v", label, raw)
	default:
		return fmt.Errorf("unknown filesystem %q (apfs, hfs, exfat)", fsType)
	}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
	}
	return nil
}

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

// fuseOptions mirrors what VeraCrypt passes on macOS.
func fuseOptions() []string {
	opts := []string{"-o", "noping_diskarb", "-o", "nobrowse"}
	_, macfuse := os.Stat("/usr/local/lib/libfuse.2.dylib")
	_, fuset := os.Stat("/usr/local/lib/libfuse-t.dylib")
	if macfuse != nil && fuset == nil { // cgofuse prefers macFUSE when both exist
		// FUSE-T's default NFS backend is subject to the "Network Volumes"
		// privacy prompt; VeraCrypt uses the SMB backend for the same reason.
		opts = append(opts, "-o", "backend=smb", "-o", "nonamedattr", "-o", "rwsize=262144")
	}
	if os.Geteuid() == 0 {
		opts = append(opts, "-o", "allow_other")
	}
	if extra := os.Getenv("YKVERA_FUSE_OPTS"); extra != "" {
		opts = append(opts, strings.Fields(extra)...)
	}
	return opts
}

// AttachOptions control how the decrypted image is attached.
type AttachOptions struct {
	NoMount    bool   // attach the device only (used for formatting)
	MountPoint string // optional; default is /Volumes/<label>
}

// Session is a volume being served over FUSE and attached with hdiutil.
type Session struct {
	vol      *vc.Volume
	host     *fuse.FileSystemHost
	fs       *imageFS
	fuseDir  string
	mounted  chan error // result of host.Mount once it returns
	Dev      string     // whole-disk device, e.g. /dev/disk5
	Entities []Entity
}

// Start serves vol over FUSE and attaches it. On error, vol is left open.
func Start(vol *vc.Volume, opt AttachOptions) (*Session, error) {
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
	s := &Session{vol: vol, host: host, fs: fs, fuseDir: dir, mounted: make(chan error, 1)}

	go func() {
		defer func() {
			if r := recover(); r != nil { // cgofuse panics when no FUSE library is found
				s.mounted <- fmt.Errorf("%v: install FUSE-T (https://www.fuse-t.org) or macFUSE", r)
			}
		}()
		if !host.Mount(dir, fuseOptions()) {
			s.mounted <- errors.New("FUSE mount failed (see messages above)")
			return
		}
		s.mounted <- nil
	}()

	select {
	case <-fs.ready:
	case err := <-s.mounted:
		os.Remove(dir)
		if err == nil {
			err = errors.New("FUSE exited before it was ready")
		}
		return nil, err
	case <-time.After(30 * time.Second):
		host.Unmount()
		return nil, errors.New("timed out waiting for the FUSE mount")
	}

	if err := s.attach(opt); err != nil {
		s.stopFUSE()
		return nil, err
	}
	return s, nil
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
			return fmt.Errorf("hdiutil attach: %v: %s", err, strings.TrimSpace(string(ee.Stderr)))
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
	var err error
	select {
	case err = <-s.mounted:
	case <-time.After(30 * time.Second):
		err = errors.New("FUSE did not shut down")
	}
	os.Remove(s.fuseDir)
	return err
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

module ykvera

go 1.27.1

require (
	github.com/go-encryptions/serpent v0.4.1
	github.com/go-encryptions/xts v0.4.1
	github.com/godbus/dbus/v5 v5.2.4
	github.com/sstallion/go-hid v0.15.0
	github.com/winfsp/cgofuse v1.6.0
	golang.org/x/crypto v0.59.0
	golang.org/x/sys v0.50.0
	golang.org/x/term v0.48.0
)

// Local fork of cgofuse: FUSE-T is linked statically instead of loaded with dlopen.
replace github.com/winfsp/cgofuse => ./third_party/cgofuse

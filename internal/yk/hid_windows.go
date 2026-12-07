// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0
// Parts follow Yubico's ykpers (BSD-2-Clause), see THIRD_PARTY_NOTICES.md.

//go:build windows

package yk

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	yubicoVID = 0x1050

	usagePageGenericDesktop = 0x01
	usageKeyboard           = 0x06
)

var hidGUID = windows.GUID{
	Data1: 0x4d1e55b2,
	Data2: 0xf16f,
	Data3: 0x11cf,
	Data4: [8]byte{0x88, 0xcb, 0x00, 0x11, 0x11, 0x00, 0x00, 0x30},
}

var (
	hidDLL      = windows.NewLazySystemDLL("hid.dll")
	setupapiDLL = windows.NewLazySystemDLL("setupapi.dll")

	procSetupDiGetClassDevsW             = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInterfaces      = setupapiDLL.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceInterfaceDetailW = setupapiDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDeviceInfoList     = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")

	procHidDGetAttributes     = hidDLL.NewProc("HidD_GetAttributes")
	procHidDGetPreparsedData  = hidDLL.NewProc("HidD_GetPreparsedData")
	procHidDFreePreparsedData = hidDLL.NewProc("HidD_FreePreparsedData")
	procHidPGetCaps           = hidDLL.NewProc("HidP_GetCaps")
	procHidDGetFeature        = hidDLL.NewProc("HidD_GetFeature")
	procHidDSetFeature        = hidDLL.NewProc("HidD_SetFeature")
)

type hidTransport struct {
	h windows.Handle
}

type hiddAttributes struct {
	Size          uint32
	VendorID      uint16
	ProductID     uint16
	VersionNumber uint16
}

type hidpCaps struct {
	Usage                   uint16
	UsagePage               uint16
	InputReportByteLength   uint16
	OutputReportByteLength  uint16
	FeatureReportByteLength uint16
	Reserved                [17]uint16
	NotUsed                 [10]uint16
}

type hidDevice struct {
	Path      string
	VendorID  uint16
	ProductID uint16
	UsagePage uint16
	Usage     uint16
	Err       string
}

func enumerateHID() ([]hidDevice, error) {
	paths, err := listHIDPaths()
	if err != nil {
		return nil, err
	}

	devices := make([]hidDevice, 0, len(paths))
	for _, path := range paths {
		device := hidDevice{Path: path}

		h, err := openHID(path)
		if err != nil {
			device.Err = err.Error()
			devices = append(devices, device)
			continue
		}

		attrs, err := hidGetAttributes(h)
		if err != nil {
			device.Err = err.Error()
			windows.CloseHandle(h)
			devices = append(devices, device)
			continue
		}
		device.VendorID = attrs.VendorID
		device.ProductID = attrs.ProductID

		caps, err := hidGetCaps(h)
		if err != nil {
			device.Err = err.Error()
		} else {
			device.UsagePage = caps.UsagePage
			device.Usage = caps.Usage
		}
		windows.CloseHandle(h)
		devices = append(devices, device)
	}
	return devices, nil
}

type spDeviceInterfaceData struct {
	CbSize             uint32
	InterfaceClassGuid windows.GUID
	Flags              uint32
	Reserved           uintptr
}

func listHIDPaths() ([]string, error) {
	const (
		digcfPresent         = 0x02
		digcfDeviceInterface = 0x10
	)

	guid := hidGUID
	handle, _, err := procSetupDiGetClassDevsW.Call(
		uintptr(unsafe.Pointer(&guid)), 0, 0, digcfPresent|digcfDeviceInterface)
	if handle == uintptr(windows.InvalidHandle) {
		return nil, err
	}
	defer procSetupDiDestroyDeviceInfoList.Call(handle)

	detailCbSize := uint32(6)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		detailCbSize = 8
	}

	var paths []string
	for index := uint32(0); ; index++ {
		var data spDeviceInterfaceData
		data.CbSize = uint32(unsafe.Sizeof(data))

		ok, _, enumErr := procSetupDiEnumDeviceInterfaces.Call(
			handle, 0, uintptr(unsafe.Pointer(&guid)), uintptr(index),
			uintptr(unsafe.Pointer(&data)))
		if ok == 0 {
			if enumErr == windows.ERROR_NO_MORE_ITEMS {
				break
			}
			return nil, enumErr
		}

		var required uint32
		procSetupDiGetDeviceInterfaceDetailW.Call(
			handle, uintptr(unsafe.Pointer(&data)), 0, 0,
			uintptr(unsafe.Pointer(&required)), 0)
		if required == 0 {
			continue
		}

		buf := make([]byte, required)
		binary.LittleEndian.PutUint32(buf, detailCbSize)
		ok, _, detailErr := procSetupDiGetDeviceInterfaceDetailW.Call(
			handle, uintptr(unsafe.Pointer(&data)),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
		if ok == 0 {
			if detailErr != nil {
				return nil, detailErr
			}
			continue
		}
		if len(buf) <= 4 {
			continue
		}
		units := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), (len(buf)-4)/2)
		paths = append(paths, windows.UTF16ToString(units))
	}
	return paths, nil
}

func openOTP() (*hidTransport, error) {
	devices, err := enumerateHID()
	if err != nil {
		return nil, fmt.Errorf("yk: enumerate HID devices: %w", err)
	}

	var paths []string
	yubicoSeen := 0
	for _, device := range devices {
		if device.VendorID == yubicoVID || strings.Contains(strings.ToLower(device.Path), "vid_1050") {
			yubicoSeen++
		}
		if device.Err == "" && device.VendorID == yubicoVID &&
			device.UsagePage == usagePageGenericDesktop && device.Usage == usageKeyboard {
			paths = append(paths, device.Path)
		}
	}

	switch len(paths) {
	case 0:
		if yubicoSeen > 0 {
			return nil, fmt.Errorf("%w: YubiKey seen, but no OTP keyboard interface; enable OTP or close YubiKey Manager", ErrNoKey)
		}
		return nil, fmt.Errorf("%w: no YubiKey visible to Windows", ErrNoKey)
	case 1:
		h, err := openHID(paths[0])
		if err != nil {
			return nil, fmt.Errorf("yk: open YubiKey OTP interface: %w", err)
		}
		return &hidTransport{h: h}, nil
	default:
		return nil, errors.New("yk: more than one YubiKey OTP interface found; plug in only the one to use")
	}
}

// Diagnose returns the HID interfaces relevant to the YubiKey, including open
// and capability errors. It is used by `ykvera-win hid-diagnose`.
func Diagnose() string {
	devices, err := enumerateHID()
	if err != nil {
		return "HID enumeration failed: " + err.Error()
	}

	var b strings.Builder
	b.WriteString("HID backend: setupapi\n")
	fmt.Fprintf(&b, "HID interfaces: %d\n", len(devices))
	relevant := 0
	for _, device := range devices {
		if device.VendorID != yubicoVID &&
			!strings.Contains(strings.ToLower(device.Path), "vid_1050") {
			continue
		}
		relevant++
		fmt.Fprintf(&b, "%s\n", device.Path)
		fmt.Fprintf(&b, "  VID=%04x PID=%04x UsagePage=%04x Usage=%04x",
			device.VendorID, device.ProductID, device.UsagePage, device.Usage)
		if device.Err != "" {
			fmt.Fprintf(&b, " error=%s", device.Err)
		}
		b.WriteString("\n")
	}
	if relevant == 0 {
		b.WriteString("No HID interface with VID 1050 found.\n")
	}
	return b.String()
}

func openHID(path string) (windows.Handle, error) {
	candidates := []string{path}
	if len(path) >= 4 && strings.EqualFold(path[len(path)-4:], `\KBD`) {
		candidates = []string{path[:len(path)-4], path}
	}

	var lastErr error
	for _, candidate := range candidates {
		for _, access := range []uint32{
			windows.GENERIC_WRITE,
			0,
			windows.GENERIC_READ | windows.GENERIC_WRITE,
			windows.GENERIC_READ,
		} {
			pathPtr, err := windows.UTF16PtrFromString(candidate)
			if err != nil {
				lastErr = err
				continue
			}
			h, err := windows.CreateFile(pathPtr, access,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
				nil, windows.OPEN_EXISTING, 0, 0)
			if err == nil {
				return h, nil
			}
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("yk: no HID path candidates")
	}
	return 0, lastErr
}

func hidGetAttributes(h windows.Handle) (hiddAttributes, error) {
	var attrs hiddAttributes
	attrs.Size = uint32(unsafe.Sizeof(attrs))
	ok, _, err := procHidDGetAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&attrs)))
	if ok == 0 {
		return attrs, win32Error("HidD_GetAttributes", err)
	}
	return attrs, nil
}

func hidGetCaps(h windows.Handle) (hidpCaps, error) {
	var preparsed uintptr
	ok, _, err := procHidDGetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&preparsed)))
	if ok == 0 {
		return hidpCaps{}, win32Error("HidD_GetPreparsedData", err)
	}
	defer procHidDFreePreparsedData.Call(preparsed)

	var caps hidpCaps
	status, _, _ := procHidPGetCaps.Call(preparsed, uintptr(unsafe.Pointer(&caps)))
	if int32(status) < 0 {
		return caps, fmt.Errorf("yk: HidP_GetCaps status 0x%08x", uint32(status))
	}
	return caps, nil
}

func (t *hidTransport) getFeature() ([reportSize]byte, error) {
	var out [reportSize]byte
	buf := make([]byte, reportSize+1)
	ok, _, err := procHidDGetFeature.Call(uintptr(t.h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ok == 0 {
		return out, win32Error("HidD_GetFeature", err)
	}
	copy(out[:], buf[1:])
	return out, nil
}

func (t *hidTransport) setFeature(r [reportSize]byte) error {
	buf := make([]byte, reportSize+1)
	copy(buf[1:], r[:])
	ok, _, err := procHidDSetFeature.Call(uintptr(t.h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ok == 0 {
		return win32Error("HidD_SetFeature", err)
	}
	return nil
}

func (t *hidTransport) close() {
	if t.h != 0 {
		windows.CloseHandle(t.h)
		t.h = 0
	}
}

func win32Error(op string, err error) error {
	if err == nil || err == windows.ERROR_SUCCESS {
		return fmt.Errorf("yk: %s failed", op)
	}
	return fmt.Errorf("yk: %s: %w", op, err)
}

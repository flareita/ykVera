//go:build windows

package yk

import (
	"errors"
	"fmt"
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
	hidDLL = windows.NewLazySystemDLL("hid.dll")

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
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint32
	NumberInputButtonCaps     uint32
	NumberInputValueCaps      uint32
	NumberInputDataIndices    uint32
	NumberOutputButtonCaps    uint32
	NumberOutputValueCaps     uint32
	NumberOutputDataIndices   uint32
	NumberFeatureButtonCaps   uint32
	NumberFeatureValueCaps    uint32
	NumberFeatureDataIndices  uint32
}

func openOTP() (*hidTransport, error) {
	paths, err := windows.CM_Get_Device_Interface_List("", &hidGUID,
		windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil {
		return nil, fmt.Errorf("yk: enumerate HID devices: %w", err)
	}

	var matches []windows.Handle
	for _, path := range paths {
		h, err := openHID(path)
		if err != nil {
			continue
		}

		attrs, err := hidGetAttributes(h)
		if err != nil || attrs.VendorID != yubicoVID {
			windows.CloseHandle(h)
			continue
		}

		caps, err := hidGetCaps(h)
		if err != nil {
			windows.CloseHandle(h)
			continue
		}
		if caps.UsagePage == usagePageGenericDesktop && caps.Usage == usageKeyboard {
			matches = append(matches, h)
			continue
		}
		windows.CloseHandle(h)
	}

	switch len(matches) {
	case 0:
		return nil, ErrNoKey
	case 1:
		return &hidTransport{h: matches[0]}, nil
	default:
		for _, h := range matches {
			windows.CloseHandle(h)
		}
		return nil, errors.New("yk: more than one YubiKey connected; plug in only the one to use")
	}
}

func openHID(path string) (windows.Handle, error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(pathPtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, err
	}
	return h, nil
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
	ok, _, err := procHidDGetFeature.Call(uintptr(t.h),
		uintptr(unsafe.Pointer(&out[0])), uintptr(reportSize))
	if ok == 0 {
		return out, win32Error("HidD_GetFeature", err)
	}
	return out, nil
}

func (t *hidTransport) setFeature(r [reportSize]byte) error {
	ok, _, err := procHidDSetFeature.Call(uintptr(t.h),
		uintptr(unsafe.Pointer(&r[0])), uintptr(reportSize))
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

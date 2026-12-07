// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

// Package winioctl talks to the VeraCrypt kernel driver on Windows.
//
// The structs and IOCTL codes are pinned to VeraCrypt 1.26.31. VeraCrypt
// declares them with #pragma pack(1), so the driver interface is encoded into a
// byte buffer instead of being mirrored with Go structs.
package winioctl

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && cgo && (android || goffi_cgo_dl) && (amd64 || arm64) && !goffi_static

package syscall

import "github.com/go-webgpu/goffi/internal/dl"

// errnoFnAddr is the errno accessor's address, taken through cgo once:
// Bionic's __errno on Android, __errno_location on glibc and musl.
var errnoFnAddr = dl.ErrnoAddr()

// ErrnoFnAddr returns the errno accessor's address. It is never zero here: the
// accessor is linked in, so a C library without it fails the link.
func ErrnoFnAddr() uintptr {
	return errnoFnAddr
}

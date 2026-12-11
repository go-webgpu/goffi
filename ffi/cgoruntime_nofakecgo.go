// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && (amd64 || arm64) && !(android && amd64) && !goffi_static && !cgo && nofakecgo

package ffi

import (
	_ "unsafe" // for go:linkname
)

// runtimeIscgo is true once a cgo runtime is linked in: runtime/cgo, goffi's
// internal/fakecgo or another library's copy of it (purego's).
//
//go:linkname runtimeIscgo runtime.iscgo
var runtimeIscgo bool

func checkCgoRuntime() error {
	if !runtimeIscgo {
		return ErrNoCgoRuntime
	}
	return nil
}

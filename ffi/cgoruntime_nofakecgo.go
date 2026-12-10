// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && (amd64 || arm64) && !(android && amd64) && !goffi_static && !cgo && nofakecgo

package ffi

import (
	"errors"
	_ "unsafe" // for go:linkname
)

// runtimeIscgo is true once a cgo runtime is linked in: runtime/cgo, goffi's
// internal/fakecgo or another library's copy of it (purego's).
//
//go:linkname runtimeIscgo runtime.iscgo
var runtimeIscgo bool

// errNoCgoRuntime: -tags nofakecgo drops goffi's fakecgo for a binary that
// gets one from another package (purego). Without one, runtime.cgocall dies
// with "fatal error: cgocall unavailable" on the first call.
var errNoCgoRuntime = errors.New("built with -tags nofakecgo, but no package in the binary provides " +
	"the cgo runtime (import github.com/ebitengine/purego, or drop the tag)")

func checkCgoRuntime() error {
	if !runtimeIscgo {
		return errNoCgoRuntime
	}
	return nil
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !windows && (!goffi_static || !((amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64)))

// This file builds on every target but Windows, except goffi_static builds
// of the supported set, which is
// (amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64),
// plus windows. Keep it in step, when a platform is added, with the files
// that test it: ffi/platform_other.go, ffi/platform_other_test.go,
// ffi/cname.go, ffi/init_amd64.go, ffi/init_arm64.go, ffi/callback.go,
// ffi/callback_amd64.s, ffi/fakecgo_unix.go, ffi/fakecgo_static.go and
// internal/syscall/errno_{other,unix,static,android_cgo}.go.

package ffi

import (
	"strings"
	"syscall"
)

// checkCName rejects library and symbol names that contain a NUL byte.
// dlopen and dlsym take C strings, so such a name would be silently cut at
// the NUL and could load or resolve a different object. The error matches
// what syscall.BytePtrFromString (used on Windows) reports: syscall.EINVAL.
func checkCName(operation, name string) error {
	if strings.IndexByte(name, 0) >= 0 {
		return &LibraryError{Operation: operation, Name: name, Err: syscall.EINVAL}
	}
	return nil
}

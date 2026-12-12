// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !windows && !((amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64))

// The supported set, which this file's constraint negates, is
// (amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64),
// plus windows. Keep it in step, when a platform is added, with the files
// that test it: ffi/platform_other.go, ffi/platform_other_test.go,
// ffi/cname.go, ffi/init_amd64.go, ffi/init_arm64.go, ffi/callback.go,
// ffi/callback_amd64.s, ffi/fakecgo_unix.go, ffi/fakecgo_static.go and
// internal/syscall/errno_{other,unix,static,android_cgo}.go.

// Fallback for the platforms goffi has no call path for (386, arm, riscv64,
// loong64, ppc64le, s390x, openbsd, illumos, android/amd64, ...).
// The package compiles there, so a program or library that imports goffi
// still builds for every target, and every entry point fails at run time
// instead: the library functions with *UnsupportedPlatformError,
// PrepareCallInterface and CallFunction with types.ErrUnsupportedArchitecture,
// and NewCallback with a panic.

package ffi

import (
	"runtime"
	"unsafe"
)

// RTLD flags, defined for API parity with the supported Unix targets; they
// have no effect here.
const (
	RTLD_NOW    = 0
	RTLD_GLOBAL = 0
)

// unsupportedPlatform is the error for this platform.
func unsupportedPlatform() error {
	return &UnsupportedPlatformError{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

// LoadLibrary reports *UnsupportedPlatformError on this platform.
func LoadLibrary(name string) (unsafe.Pointer, error) {
	if err := checkCName("load", name); err != nil {
		return nil, err
	}
	return nil, &LibraryError{Operation: "load", Name: name, Err: unsupportedPlatform()}
}

// GetSymbol reports *UnsupportedPlatformError on this platform.
func GetSymbol(handle unsafe.Pointer, name string) (unsafe.Pointer, error) {
	if err := checkCName("symbol", name); err != nil {
		return nil, err
	}
	return nil, &LibraryError{Operation: "symbol", Name: name, Err: unsupportedPlatform()}
}

// FreeLibrary returns nil for a nil handle, as on every platform, and
// otherwise reports *UnsupportedPlatformError (no handle can exist here).
func FreeLibrary(handle unsafe.Pointer) error {
	if handle == nil {
		return nil
	}
	return &LibraryError{Operation: "free", Err: unsupportedPlatform()}
}

// NewCallback panics on this platform: there is no trampoline for C to call.
func NewCallback(fn any) uintptr {
	panic("ffi: " + unsupportedPlatform().Error())
}

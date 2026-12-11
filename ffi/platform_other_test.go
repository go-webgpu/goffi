// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !windows && !((amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64))

// The supported set, which this file's constraint negates, is
// (amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64),
// plus windows. Keep it in step with ffi/platform_other.go,
// ffi/platform_other_test.go, ffi/cname.go, ffi/init_amd64.go, ffi/init_arm64.go
// and internal/syscall/errno_other.go when a platform is added.

package ffi

import (
	"errors"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// On a platform without a call path the package still builds, and every
// entry point reports the platform as unsupported at run time.
func TestUnsupportedPlatform(t *testing.T) {
	var up *UnsupportedPlatformError
	if _, err := LoadLibrary("libc.so"); !errors.As(err, &up) {
		t.Fatalf("LoadLibrary error = %v, want *UnsupportedPlatformError", err)
	}
	if _, err := GetSymbol(nil, "strlen"); !errors.As(err, &up) {
		t.Fatalf("GetSymbol error = %v, want *UnsupportedPlatformError", err)
	}
	if err := FreeLibrary(nil); err != nil {
		t.Fatalf("FreeLibrary(nil) = %v, want nil as on every platform", err)
	}
	var b byte
	if err := FreeLibrary(unsafe.Pointer(&b)); !errors.As(err, &up) {
		t.Fatalf("FreeLibrary error = %v, want *UnsupportedPlatformError", err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, nil); !errors.Is(err, types.ErrUnsupportedArchitecture) {
		t.Fatalf("PrepareCallInterface error = %v, want ErrUnsupportedArchitecture", err)
	}
	fn := unsafe.Pointer(&cif) // never called
	if _, err := CallFunction(&cif, fn, nil, nil); err == nil {
		t.Fatal("CallFunction succeeded on an unsupported platform")
	}
	defer func() {
		msg, _ := recover().(string)
		if !strings.Contains(msg, "unsupported platform") {
			t.Fatalf("NewCallback panic = %q, want unsupported platform", msg)
		}
	}()
	NewCallback(func() {})
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows && amd64

package ffi

import (
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// CallFunction reports the thread's last-error value as errno on Windows
// amd64, read right after the call on the thread that made it.
func TestCallFunction_ReturnsLastErrorOnWindows(t *testing.T) {
	k32, err := LoadLibrary("kernel32.dll")
	if err != nil {
		t.Fatal(err)
	}
	setLastError, err := GetSymbol(k32, "SetLastError")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{types.UInt32TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []uint32{uint32(syscall.ERROR_FILE_NOT_FOUND), 0, 0x20000001} {
		v := code
		errno, err := CallFunction(&cif, setLastError, nil, []unsafe.Pointer{unsafe.Pointer(&v)})
		if err != nil {
			t.Fatal(err)
		}
		if uint32(errno) != code {
			t.Errorf("SetLastError(%#x): errno = %#x, want %#x", code, uint32(errno), code)
		}
	}
}

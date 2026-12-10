// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows && amd64

package ffi

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// CreateFontW takes 14 parameters: more than the 13 argument slots the
// Windows path used to accept.
func TestWindows_FourteenArgumentCall(t *testing.T) {
	gdi32, err := LoadLibrary("gdi32.dll")
	if err != nil {
		t.Fatal(err)
	}
	createFont, err := GetSymbol(gdi32, "CreateFontW")
	if err != nil {
		t.Fatal(err)
	}
	deleteObject, err := GetSymbol(gdi32, "DeleteObject")
	if err != nil {
		t.Fatal(err)
	}
	i32, u32, ptr := types.SInt32TypeDescriptor, types.UInt32TypeDescriptor, types.PointerTypeDescriptor
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, ptr, []*types.TypeDescriptor{
		i32, i32, i32, i32, i32, u32, u32, u32, u32, u32, u32, u32, u32, ptr,
	}); err != nil {
		t.Fatalf("PrepareCallInterface(14 args): %v", err)
	}
	height, weight := int32(-16), int32(400)
	var zero int32
	var uzero uint32
	face := []uint16{'A', 'r', 'i', 'a', 'l', 0}
	facePtr := unsafe.Pointer(&face[0])
	args := []unsafe.Pointer{
		unsafe.Pointer(&height), unsafe.Pointer(&zero), unsafe.Pointer(&zero), unsafe.Pointer(&zero),
		unsafe.Pointer(&weight), unsafe.Pointer(&uzero), unsafe.Pointer(&uzero), unsafe.Pointer(&uzero),
		unsafe.Pointer(&uzero), unsafe.Pointer(&uzero), unsafe.Pointer(&uzero), unsafe.Pointer(&uzero),
		unsafe.Pointer(&uzero), unsafe.Pointer(&facePtr),
	}
	var hfont unsafe.Pointer
	if _, err := CallFunction(&cif, createFont, unsafe.Pointer(&hfont), args); err != nil {
		t.Fatalf("CreateFontW: %v", err)
	}
	if hfont == nil {
		t.Fatal("CreateFontW returned NULL")
	}
	var dcif types.CallInterface
	if err := PrepareCallInterface(&dcif, types.DefaultCall, i32, []*types.TypeDescriptor{ptr}); err != nil {
		t.Fatal(err)
	}
	var ok int32
	if _, err := CallFunction(&dcif, deleteObject, unsafe.Pointer(&ok), []unsafe.Pointer{unsafe.Pointer(&hfont)}); err != nil || ok == 0 {
		t.Fatalf("DeleteObject = %d, %v", ok, err)
	}

	// The limit is SyscallN's 42 arguments on Go 1.25/1.26.
	many := make([]*types.TypeDescriptor, 43)
	for i := range many {
		many[i] = types.UInt64TypeDescriptor
	}
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, many); !errors.Is(err, ErrTooManyArguments) {
		t.Fatalf("PrepareCallInterface(43 args) = %v, want ErrTooManyArguments", err)
	}
}

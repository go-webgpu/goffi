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

	// 42 is goffi's Windows slot cap (SyscallN's fixed limit on Go 1.25/1.26).
	many := make([]*types.TypeDescriptor, 43)
	for i := range many {
		many[i] = types.UInt64TypeDescriptor
	}
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, many); !errors.Is(err, ErrTooManyArguments) {
		t.Fatalf("PrepareCallInterface(43 args) = %v, want ErrTooManyArguments", err)
	}
}

// Win64 gives each argument one slot (structs other than 1, 2, 4 or 8 bytes
// go by reference) and a hidden struct-result pointer one more; the limit is
// 42 slots. PrepareCallInterface used to count registers by class instead,
// accepting calls the call path then rejected and rejecting valid ones.
func TestWindows_ArgumentSlotCount(t *testing.T) {
	i64, f64 := types.SInt64TypeDescriptor, types.DoubleTypeDescriptor
	s16 := &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{i64, i64}}
	s24 := &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{i64, i64, i64}}
	rep := func(td *types.TypeDescriptor, n int) []*types.TypeDescriptor {
		r := make([]*types.TypeDescriptor, n)
		for i := range r {
			r[i] = td
		}
		return r
	}
	cases := []struct {
		name string
		conv types.CallingConvention
		ret  *types.TypeDescriptor
		args []*types.TypeDescriptor
		ok   bool
	}{
		{"42 ints", types.DefaultCall, i64, rep(i64, 42), true},
		{"43 ints", types.DefaultCall, i64, rep(i64, 43), false},
		{"struct result + 41 ints", types.DefaultCall, s24, rep(i64, 41), true},
		{"struct result + 42 ints", types.DefaultCall, s24, rep(i64, 42), false},
		{"42 ints + 4 doubles", types.DefaultCall, i64, append(rep(i64, 42), rep(f64, 4)...), false},
		{"38 ints + 4 doubles", types.DefaultCall, i64, append(rep(i64, 38), rep(f64, 4)...), true},
		{"22 16-byte structs", types.DefaultCall, i64, rep(s16, 22), true},
		{"100 24-byte structs", types.DefaultCall, i64, rep(s24, 100), false},
		{"GNU Windows, 14 ints", types.GnuWindowsCallingConvention, i64, rep(i64, 14), true},
	}
	for _, c := range cases {
		var cif types.CallInterface
		err := PrepareCallInterface(&cif, c.conv, c.ret, c.args)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && !errors.Is(err, ErrTooManyArguments) {
			t.Errorf("%s: err = %v, want ErrTooManyArguments", c.name, err)
		}
	}
}

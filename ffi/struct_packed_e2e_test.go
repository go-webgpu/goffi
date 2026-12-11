// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd || windows) && (amd64 || arm64) && !goffi_static

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// packedCI mirrors C's struct __attribute__((packed)) { char c; int32_t i; }.
type packedCI struct{ b [5]byte }

func (p packedCI) c() byte  { return p.b[0] }
func (p packedCI) i() int32 { return *(*int32)(unsafe.Pointer(&p.b[1])) }
func newPackedCI(c byte, i int32) packedCI {
	var p packedCI
	p.b[0] = c
	*(*int32)(unsafe.Pointer(&p.b[1])) = i
	return p
}

var packedCIType = &types.TypeDescriptor{
	Kind:      types.StructType,
	Size:      5,
	Alignment: 1,
	Members: []*types.TypeDescriptor{
		types.UInt8TypeDescriptor,
		{Kind: types.SInt32Type, Size: 4, Alignment: 1}, // unaligned at offset 1
	},
}

// A packed struct with an unaligned member is MEMORY class on System V amd64.
// Before the fix goffi passed it in a register (wrong value) and, as a result,
// read the int argument as the hidden result pointer (segfault).
func TestStructPacked_ArgAndReturn(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	take, err := GetSymbol(structTestLib, "take_packed_ci")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	err = PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.SInt64TypeDescriptor, packedCIType, types.SInt64TypeDescriptor})
	if err != nil {
		t.Fatal(err)
	}
	a, b := int64(7), int64(8)
	p := newPackedCI('x', 12345)
	var got int64
	_, err = CallFunction(&cif, take, unsafe.Pointer(&got),
		[]unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&p), unsafe.Pointer(&b)})
	if err != nil {
		t.Fatal(err)
	}
	if got != 12345 {
		t.Fatalf("take_packed_ci(7, {'x', 12345}, 8) = %d, want 12345", got)
	}

	ret, err := GetSymbol(structTestLib, "return_packed_ci")
	if err != nil {
		t.Fatal(err)
	}
	var rcif types.CallInterface
	if err := PrepareCallInterface(&rcif, types.DefaultCall, packedCIType,
		[]*types.TypeDescriptor{types.SInt32TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	i := int32(0x1234)
	var out packedCI
	if _, err := CallFunction(&rcif, ret, unsafe.Pointer(&out), []unsafe.Pointer{unsafe.Pointer(&i)}); err != nil {
		t.Fatal(err)
	}
	if out.c() != 'x' || out.i() != 0x1234 {
		t.Fatalf("return_packed_ci(0x1234) = {%q, %#x}, want {'x', 0x1234}", out.c(), out.i())
	}
}

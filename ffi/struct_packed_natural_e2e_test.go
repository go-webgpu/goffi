// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && amd64 && !goffi_static

package ffi

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

const naturalLayoutC = `
#include <stdint.h>
struct tagged { uint8_t tag; uint8_t data[7]; };          /* 8 bytes, natural, INTEGER class */
struct ci { int8_t c; int32_t i; };                        /* 8 bytes, natural, INTEGER class */
struct i3c { int32_t id; uint8_t rgb[3]; uint8_t a; };     /* 8 bytes, natural, INTEGER class */
int64_t nat_take_tagged(int64_t a, struct tagged s, int64_t b) { return a*1000000 + s.tag*1000 + s.data[6]*10 + b; }
int64_t nat_take_ci(int64_t a, struct ci s, int64_t b) { return a*1000000 + s.c*1000 + s.i*10 + b; }
int64_t nat_take_i3c(int64_t a, struct i3c s, int64_t b) { return a*1000000 + s.id*1000 + s.rgb[2]*10 + b; }
struct tagged nat_ret_tagged(int64_t seed) { struct tagged s = { (uint8_t)seed, {1,2,3,4,5,6,(uint8_t)(seed+1)} }; return s; }
`

func naturalLayoutLib(t *testing.T) unsafe.Pointer {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("no gcc")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "natural.c")
	if err := os.WriteFile(src, []byte(naturalLayoutC), 0o644); err != nil {
		t.Fatal(err)
	}
	so := filepath.Join(dir, "libnatural.so")
	if out, err := exec.Command("gcc", "-shared", "-fPIC", "-O1", "-o", so, src).CombinedOutput(); err != nil {
		t.Fatalf("gcc: %v\n%s", err, out)
	}
	lib, err := LoadLibrary(so)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func naturalLayoutTake(t *testing.T, lib unsafe.Pointer, name string, td *types.TypeDescriptor, val unsafe.Pointer) int64 {
	t.Helper()
	fn, err := GetSymbol(lib, name)
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.SInt64TypeDescriptor, td, types.SInt64TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	a, b := int64(7), int64(8)
	var got int64
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&got),
		[]unsafe.Pointer{unsafe.Pointer(&a), val, unsafe.Pointer(&b)}); err != nil {
		t.Fatal(err)
	}
	return got
}

// A char array member written as one member of an integer kind with the
// array's size: {uint8 tag; uint8 data[7]}. Nothing is packed or unaligned,
// the struct is INTEGER class and goes in a register.
func TestPackedCheck_ArrayMemberIsNotUnaligned(t *testing.T) {
	lib := naturalLayoutLib(t)
	td := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 1, Members: []*types.TypeDescriptor{
		types.UInt8TypeDescriptor,
		{Kind: types.UInt8Type, Size: 7, Alignment: 1}, // uint8_t data[7]
	}}
	v := [8]byte{9, 1, 2, 3, 4, 5, 6, 5}
	want := int64(7*1000000 + 9*1000 + 5*10 + 8)
	if got := naturalLayoutTake(t, lib, "nat_take_tagged", td, unsafe.Pointer(&v)); got != want {
		t.Errorf("nat_take_tagged = %d, want %d", got, want)
	}

	// The same as a result: gcc returns it in RAX; goffi must not pass a hidden pointer.
	_, err := GetSymbol(lib, "nat_ret_tagged")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, td, []*types.TypeDescriptor{types.SInt64TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	if cif.Flags&types.ReturnViaPointer != 0 {
		t.Errorf("result of struct{uint8; uint8[7]} classified as returned through a hidden pointer (Flags=%#x); gcc returns it in RAX", cif.Flags)
	}
}

// {int32 id; uint8 rgb[3]; uint8 a} with rgb as one 3-byte member.
func TestPackedCheck_ThreeByteArrayMemberIsNotUnaligned(t *testing.T) {
	lib := naturalLayoutLib(t)
	td := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 4, Members: []*types.TypeDescriptor{
		types.SInt32TypeDescriptor,
		{Kind: types.UInt8Type, Size: 3, Alignment: 1}, // uint8_t rgb[3] at offset 4
		types.UInt8TypeDescriptor,
	}}
	type i3c struct {
		id  int32
		rgb [3]byte
		a   byte
	}
	v := i3c{id: 3, rgb: [3]byte{1, 2, 4}, a: 9}
	want := int64(7*1000000 + 3*1000 + 4*10 + 8)
	if got := naturalLayoutTake(t, lib, "nat_take_i3c", td, unsafe.Pointer(&v)); got != want {
		t.Errorf("nat_take_i3c = %d, want %d", got, want)
	}
}

// A natural (not packed) {int8; int32} whose member descriptors leave
// Alignment at 0 ("not given"), with Size and Alignment set on the struct.
func TestPackedCheck_MemberAlignmentZeroIsNatural(t *testing.T) {
	lib := naturalLayoutLib(t)
	td := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 4, Members: []*types.TypeDescriptor{
		{Kind: types.SInt8Type, Size: 1},
		{Kind: types.SInt32Type, Size: 4},
	}}
	type ci struct {
		c int8
		i int32
	}
	v := ci{c: 5, i: 6}
	want := int64(7*1000000 + 5*1000 + 6*10 + 8)
	if got := naturalLayoutTake(t, lib, "nat_take_ci", td, unsafe.Pointer(&v)); got != want {
		t.Errorf("nat_take_ci = %d, want %d", got, want)
	}
}

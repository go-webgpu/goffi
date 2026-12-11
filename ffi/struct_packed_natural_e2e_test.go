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
struct __attribute__((packed)) pci { int8_t c; int32_t i; };  /* 5 bytes, int32 at 1: MEMORY class */
int64_t nat_take_pci(int64_t a, struct pci s, int64_t b) { return a*1000000 + s.c*1000 + s.i*10 + b; }
struct pci nat_ret_pci(int64_t a, int64_t seed) { struct pci s = { (int8_t)a, (int32_t)seed }; return s; }
struct iq { int32_t a; int64_t b; };  /* 16 bytes, natural, INTEGER class */
int64_t nat_take_iq(int64_t x, struct iq s, int64_t y) { return x*1000000 + s.a*1000 + s.b*10 + y; }
struct f4 { float v[4]; };    /* SSE, SSE */
struct d2 { double v[2]; };   /* SSE, SSE */
double nat_sum_f4(struct f4 s) { return s.v[0] + s.v[1] + s.v[2] + s.v[3]; }
double nat_sum_d2(struct d2 s) { return s.v[0] + s.v[1]; }
struct f4 nat_ret_f4(void) { struct f4 s = { {1, 2, 3, 4} }; return s; }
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

// The form the README gives for packed structs: Size and Alignment set on the
// struct, members left as the predefined descriptors. The struct's Alignment
// of 1 caps its members', so the int32 is at offset 1 and the struct is
// MEMORY class, as gcc passes and returns it.
func TestPackedCheck_StructAlignmentCapsMembers(t *testing.T) {
	lib := naturalLayoutLib(t)
	td := &types.TypeDescriptor{Kind: types.StructType, Size: 5, Alignment: 1, Members: []*types.TypeDescriptor{
		types.SInt8TypeDescriptor,
		types.SInt32TypeDescriptor,
	}}
	v := [5]byte{5, 6, 0, 0, 0} // c = 5, i = 6 at offset 1
	want := int64(7*1000000 + 5*1000 + 6*10 + 8)
	if got := naturalLayoutTake(t, lib, "nat_take_pci", td, unsafe.Pointer(&v)); got != want {
		t.Errorf("nat_take_pci = %d, want %d", got, want)
	}

	fn, err := GetSymbol(lib, "nat_ret_pci")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, td,
		[]*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	a, seed := int64(3), int64(0x01020304)
	var out [8]byte // 5 bytes of result and 3 guard bytes
	out[5], out[6], out[7] = 0xAA, 0xAA, 0xAA
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&out),
		[]unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&seed)}); err != nil {
		t.Fatal(err)
	}
	if want := [8]byte{3, 4, 3, 2, 1, 0xAA, 0xAA, 0xAA}; out != want {
		t.Errorf("nat_ret_pci(3, 0x01020304) = % x, want % x", out, want)
	}
}

// A float or double array written as one member of that kind with the
// array's size: struct { float v[4]; } as one 16-byte FloatType. Both
// eightbytes hold floats, so both are SSE.
func TestPackedCheck_FloatArrayMemberIsSSE(t *testing.T) {
	lib := naturalLayoutLib(t)
	call := func(name string, td *types.TypeDescriptor, arg unsafe.Pointer) float64 {
		t.Helper()
		fn, err := GetSymbol(lib, name)
		if err != nil {
			t.Fatal(err)
		}
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.DoubleTypeDescriptor, []*types.TypeDescriptor{td}); err != nil {
			t.Fatal(err)
		}
		var r float64
		if _, err := CallFunction(&cif, fn, unsafe.Pointer(&r), []unsafe.Pointer{arg}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	f4 := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 4,
		Members: []*types.TypeDescriptor{{Kind: types.FloatType, Size: 16, Alignment: 4}}}
	d2 := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
		Members: []*types.TypeDescriptor{{Kind: types.DoubleType, Size: 16, Alignment: 8}}}
	fv := [4]float32{1, 2, 3, 4}
	if got := call("nat_sum_f4", f4, unsafe.Pointer(&fv)); got != 10 {
		t.Errorf("nat_sum_f4({1,2,3,4}) = %v, want 10", got)
	}
	dv := [2]float64{1.5, 2.5}
	if got := call("nat_sum_d2", d2, unsafe.Pointer(&dv)); got != 4 {
		t.Errorf("nat_sum_d2({1.5,2.5}) = %v, want 4", got)
	}

	fn, err := GetSymbol(lib, "nat_ret_f4")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, f4, nil); err != nil {
		t.Fatal(err)
	}
	var out [4]float32
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&out), nil); err != nil {
		t.Fatal(err)
	}
	if out != [4]float32{1, 2, 3, 4} {
		t.Errorf("nat_ret_f4() = %v, want [1 2 3 4]", out)
	}
}

// A natural struct whose Alignment is set smaller than its members' (here 4
// and 1 for {int32_t; int64_t}) is a wrong descriptor, but its Size of 16
// fits only the natural layout, which main used. It must not be read as
// packed: that would put the int64_t at offset 4 and pass the struct in
// memory.
func TestPackedCheck_TooSmallAlignmentKeepsNaturalLayout(t *testing.T) {
	lib := naturalLayoutLib(t)
	type iq struct {
		a int32
		b int64
	}
	v := iq{a: 3, b: 4}
	want := int64(7*1000000 + 3*1000 + 4*10 + 8)
	for _, align := range []uintptr{8, 4, 1} {
		td := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: align, Members: []*types.TypeDescriptor{
			types.SInt32TypeDescriptor,
			types.SInt64TypeDescriptor,
		}}
		if got := naturalLayoutTake(t, lib, "nat_take_iq", td, unsafe.Pointer(&v)); got != want {
			t.Errorf("Alignment %d: nat_take_iq = %d, want %d", align, got, want)
		}
	}
}

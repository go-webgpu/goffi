// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && amd64

package ffi

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// aligned(16) structs whose second eightbyte is padding go in one register,
// and the next arguments take the registers after it (testdata/structtest.c).
func TestPaddingEightbyte_E2E(t *testing.T) {
	requireStructLib(t)
	aligned16 := func(m *types.TypeDescriptor) *types.TypeDescriptor {
		return &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16, Members: []*types.TypeDescriptor{m}}
	}
	padD, padU16 := aligned16(types.DoubleTypeDescriptor), aligned16(types.UInt16TypeDescriptor)
	padF := aligned16(&types.TypeDescriptor{Kind: types.FloatType, Size: 8}) // float v[2]
	sym := func(name string) unsafe.Pointer {
		t.Helper()
		fn, err := GetSymbol(structTestLib, name)
		if err != nil {
			t.Fatal(err)
		}
		return fn
	}
	call := func(name string, ret *types.TypeDescriptor, rvalue unsafe.Pointer, argTypes []*types.TypeDescriptor, args ...unsafe.Pointer) {
		t.Helper()
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, ret, argTypes); err != nil {
			t.Fatal(err)
		}
		if _, err := CallFunction(&cif, sym(name), rvalue, args); err != nil {
			t.Fatal(err)
		}
	}
	x, y := int64(2), 3.0

	var s [16]byte
	binary.LittleEndian.PutUint64(s[:], math.Float64bits(1.5))
	var d float64
	call("pad_take_d", types.DoubleTypeDescriptor, unsafe.Pointer(&d),
		[]*types.TypeDescriptor{padD, types.SInt64TypeDescriptor, types.DoubleTypeDescriptor},
		unsafe.Pointer(&s[0]), unsafe.Pointer(&x), unsafe.Pointer(&y))
	if d != 1.5+20+300 {
		t.Errorf("pad_take_d({1.5}, 2, 3) = %v, want 321.5", d)
	}

	s = [16]byte{}
	binary.LittleEndian.PutUint16(s[:], 0xBEEF)
	var n int64
	call("pad_take_u16", types.SInt64TypeDescriptor, unsafe.Pointer(&n),
		[]*types.TypeDescriptor{padU16, types.SInt64TypeDescriptor, types.DoubleTypeDescriptor},
		unsafe.Pointer(&s[0]), unsafe.Pointer(&x), unsafe.Pointer(&y))
	if n != 0xBEEF+200000+30 {
		t.Errorf("pad_take_u16({0xBEEF}, 2, 3) = %d, want %d", n, 0xBEEF+200000+30)
	}

	// The result fills the first eightbyte; the second-eightbyte padding is
	// left alone (padding inside the first eightbyte, as in pad_u16, may be
	// written from the return register).
	untouched := bytes.Repeat([]byte{0xEE}, 8)
	out := [16]byte(bytes.Repeat([]byte{0xEE}, 16))
	v := 2.25
	call("pad_ret_d", padD, unsafe.Pointer(&out[0]), []*types.TypeDescriptor{types.DoubleTypeDescriptor}, unsafe.Pointer(&v))
	if got := math.Float64frombits(binary.LittleEndian.Uint64(out[:8])); got != 2.25 || !bytes.Equal(out[8:], untouched) {
		t.Errorf("pad_ret_d(2.25) = %x, want 2.25 then untouched padding", out)
	}

	out = [16]byte(bytes.Repeat([]byte{0xEE}, 16))
	u := uint16(0x1234)
	call("pad_ret_u16", padU16, unsafe.Pointer(&out[0]), []*types.TypeDescriptor{types.UInt16TypeDescriptor}, unsafe.Pointer(&u))
	if got := binary.LittleEndian.Uint16(out[:2]); got != 0x1234 || !bytes.Equal(out[8:], untouched) {
		t.Errorf("pad_ret_u16(0x1234) = %x, want 0x1234 then untouched padding", out)
	}

	// A float[2] member starts in the first eightbyte and takes one SSE
	// register, as XMM0 alone, also leaving the second eightbyte padding.
	fs := [16]byte{}
	binary.LittleEndian.PutUint32(fs[:4], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(fs[4:8], math.Float32bits(2.5))
	var f float32
	call("pad_take_f", types.FloatTypeDescriptor, unsafe.Pointer(&f),
		[]*types.TypeDescriptor{padF, types.SInt64TypeDescriptor, types.DoubleTypeDescriptor},
		unsafe.Pointer(&fs[0]), unsafe.Pointer(&x), unsafe.Pointer(&y))
	if f != 326.5 {
		t.Errorf("pad_take_f({1.5, 2.5}, 2, 3) = %v, want 326.5", f)
	}

	out = [16]byte(bytes.Repeat([]byte{0xEE}, 16))
	fa, fb := float32(1.25), float32(3.5)
	call("pad_ret_f", padF, unsafe.Pointer(&out[0]),
		[]*types.TypeDescriptor{types.FloatTypeDescriptor, types.FloatTypeDescriptor},
		unsafe.Pointer(&fa), unsafe.Pointer(&fb))
	gotA := math.Float32frombits(binary.LittleEndian.Uint32(out[:4]))
	gotB := math.Float32frombits(binary.LittleEndian.Uint32(out[4:8]))
	if gotA != fa || gotB != fb || !bytes.Equal(out[8:], untouched) {
		t.Errorf("pad_ret_f(1.25, 3.5) = %v, %v, padding %x; want %v, %v and untouched padding", gotA, gotB, out[8:], fa, fb)
	}
}

// A nested memberless (opaque) struct in the second eightbyte occupies it as
// INTEGER, so the parent takes two registers and is not collapsed to one.
func TestPaddingEightbyte_OpaqueNestedE2E(t *testing.T) {
	requireStructLib(t)
	fn, err := GetSymbol(structTestLib, "pad_opaque_take")
	if err != nil {
		t.Fatal(err)
	}
	opaqueTwo := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
		Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor,
			{Kind: types.StructType, Size: 8, Alignment: 8}}}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.DoubleTypeDescriptor,
		[]*types.TypeDescriptor{opaqueTwo, types.SInt64TypeDescriptor, types.DoubleTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	var s [16]byte
	binary.LittleEndian.PutUint64(s[:8], math.Float64bits(1.5))
	binary.LittleEndian.PutUint64(s[8:], 7)
	x, y := int64(2), 3.0
	var got float64
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&got),
		[]unsafe.Pointer{unsafe.Pointer(&s[0]), unsafe.Pointer(&x), unsafe.Pointer(&y)}); err != nil {
		t.Fatal(err)
	}
	if got != 328.5 {
		t.Errorf("pad_opaque_take({1.5, 7}, 2, 3) = %v, want 328.5", got)
	}
}

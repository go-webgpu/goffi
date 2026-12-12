// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && (amd64 || arm64)

package ffi

import (
	"encoding/binary"
	"math"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// C code from testdata/structtest.c calls closures made by NewClosure, so the
// C compiler decides where every argument and the result are.

func prepClosure(t *testing.T, ret *types.TypeDescriptor, args ...*types.TypeDescriptor) *types.CallInterface {
	t.Helper()
	cif := new(types.CallInterface)
	if err := PrepareCallInterface(cif, types.DefaultCall, ret, args); err != nil {
		t.Fatal(err)
	}
	return cif
}

func bytesAt(p unsafe.Pointer, n int) []byte { return unsafe.Slice((*byte)(p), n) }

// A packed {int32_t; uint8_t} (5 bytes, alignment 1), filled in by hand.
// It travels in a register. On amd64 that's because its fields are aligned:
// a packed struct with a misaligned field goes in memory, which goffi gets
// wrong until #130.
func TestClosureE2E_PackedStruct(t *testing.T) {
	pk5 := &types.TypeDescriptor{Kind: types.StructType, Size: 5, Alignment: 1,
		Members: []*types.TypeDescriptor{types.SInt32TypeDescriptor, types.UInt8TypeDescriptor}}
	cif := prepClosure(t, pk5, types.SInt32TypeDescriptor, pk5, types.DoubleTypeDescriptor)

	var x int32
	var tag uint8
	var value int32
	var d float64
	fn, err := NewClosure(cif, func(ret unsafe.Pointer, args []unsafe.Pointer) {
		x = *(*int32)(args[0])
		p := bytesAt(args[1], 5)
		value, tag = int32(binary.LittleEndian.Uint32(p)), p[4]
		d = *(*float64)(args[2])
		r := bytesAt(ret, 5)
		binary.LittleEndian.PutUint32(r, uint32(value*2))
		r[4] = tag + 1
	})
	if err != nil {
		t.Fatal(err)
	}
	var out [5]byte
	outp := unsafe.Pointer(&out)
	callCFunc(t, "cl_call_packed", types.VoidTypeDescriptor, nil,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&fn), unsafe.Pointer(&outp))
	if x != 3 || tag != 7 || value != -100000 || d != 0.5 {
		t.Errorf("closure received (%d, {%d, %d}, %v), want (3, {-100000, 7}, 0.5)", x, value, tag, d)
	}
	if got := int32(binary.LittleEndian.Uint32(out[:])); out[4] != 8 || got != -200000 {
		t.Errorf("C got {%d, %d}, want {-200000, 8}", got, out[4])
	}
}

// A struct aligned to 32 bytes, filled in by hand: passed on the stack at a
// 32-byte boundary on amd64, by reference on arm64, and returned through the
// caller's buffer.
func TestClosureE2E_OverAlignedStruct(t *testing.T) {
	al32 := &types.TypeDescriptor{Kind: types.StructType, Size: 32, Alignment: 32,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.DoubleTypeDescriptor}}
	i64 := types.SInt64TypeDescriptor
	cif := prepClosure(t, al32, i64, i64, i64, i64, i64, al32, i64, types.DoubleTypeDescriptor)

	var ints [6]int64
	var a int64
	var b, d float64
	var aligned bool
	fn, err := NewClosure(cif, func(ret unsafe.Pointer, args []unsafe.Pointer) {
		for i, k := range []int{0, 1, 2, 3, 4, 6} {
			ints[i] = *(*int64)(args[k])
		}
		aligned = uintptr(args[5])%32 == 0
		a, b = *(*int64)(args[5]), *(*float64)(unsafe.Add(args[5], 8))
		d = *(*float64)(args[7])
		*(*int64)(ret) = a * 10
		*(*float64)(unsafe.Add(ret, 8)) = b + d
	})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		A int64
		B float64
		_ [16]byte
	}
	outp := unsafe.Pointer(&out)
	callCFunc(t, "cl_call_aligned", types.VoidTypeDescriptor, nil,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&fn), unsafe.Pointer(&outp))
	if ints != [6]int64{1, 2, 3, 4, 5, 6} || a != -9 || b != 2.25 || d != 1.5 {
		t.Errorf("closure received ints %v, struct {%d, %v}, double %v; want [1 2 3 4 5 6], {-9, 2.25}, 1.5", ints, a, b, d)
	}
	if !aligned {
		t.Error("the struct argument's copy is not 32-byte aligned")
	}
	if out.A != -90 || out.B != 3.75 {
		t.Errorf("C got {%d, %v}, want {-90, 3.75}", out.A, out.B)
	}
}

// Narrow integer results, written as libffi's closures write them: a whole
// 8-byte word (ffi_arg), or only the type's bytes.
func TestClosureE2E_NarrowResults(t *testing.T) {
	var a int8
	var b uint16
	f, err := NewClosure(prepClosure(t, types.SInt8TypeDescriptor, types.SInt8TypeDescriptor, types.UInt16TypeDescriptor),
		func(ret unsafe.Pointer, args []unsafe.Pointer) {
			a, b = *(*int8)(args[0]), *(*uint16)(args[1])
			*(*int64)(ret) = int64(a) * 2 // ffi_arg, sign-extended
		})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewClosure(prepClosure(t, types.UInt8TypeDescriptor),
		func(ret unsafe.Pointer, _ []unsafe.Pointer) { *(*uint8)(ret) = 200 })
	if err != nil {
		t.Fatal(err)
	}
	var got int64
	callCFunc(t, "cl_call_narrow", types.SInt64TypeDescriptor, unsafe.Pointer(&got),
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&f), unsafe.Pointer(&g))
	if a != -3 || b != 60000 {
		t.Errorf("closure received (%d, %d), want (-3, 60000)", a, b)
	}
	if got != -6*1000+200 {
		t.Errorf("C got %d, want %d", got, -6*1000+200)
	}
}

// A closure with the signatures of the NewCallback end-to-end tests: float
// and double results, and a struct of two doubles in XMM0 and XMM1.
func TestClosureE2E_FloatResults(t *testing.T) {
	fn, err := NewClosure(prepClosure(t, types.FloatTypeDescriptor, types.SInt64TypeDescriptor),
		func(ret unsafe.Pointer, args []unsafe.Pointer) {
			*(*float32)(ret) = float32(*(*int64)(args[0])) / 4
		})
	if err != nil {
		t.Fatal(err)
	}
	a := int64(10)
	var got float32
	callCFunc(t, "cb_call_float_ret", types.FloatTypeDescriptor, unsafe.Pointer(&got),
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.SInt64TypeDescriptor},
		unsafe.Pointer(&fn), unsafe.Pointer(&a))
	if got != 2.5 {
		t.Errorf("C got %v, want 2.5", got)
	}

	f64x2 := &types.TypeDescriptor{Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor, types.DoubleTypeDescriptor}}
	fn2, err := NewClosure(prepClosure(t, f64x2, types.DoubleTypeDescriptor),
		func(ret unsafe.Pointer, args []unsafe.Pointer) {
			x := *(*float64)(args[0])
			*(*[2]float64)(ret) = [2]float64{x / 2, x * 3}
		})
	if err != nil {
		t.Fatal(err)
	}
	x := 7.0
	var out [2]float64
	outp := unsafe.Pointer(&out)
	callCFunc(t, "cb_ret_f64x2", types.VoidTypeDescriptor, nil,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.DoubleTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&fn2), unsafe.Pointer(&x), unsafe.Pointer(&outp))
	if out != [2]float64{3.5, 21} || math.IsNaN(out[0]) {
		t.Errorf("C got %v, want [3.5 21]", out)
	}
}

func TestNewClosure_RejectsUnprepared(t *testing.T) {
	if _, err := NewClosure(nil, func(unsafe.Pointer, []unsafe.Pointer) {}); err == nil {
		t.Error("nil cif: accepted")
	}
	if _, err := NewClosure(&types.CallInterface{}, func(unsafe.Pointer, []unsafe.Pointer) {}); err == nil {
		t.Error("unprepared cif: accepted")
	}
	if _, err := NewClosure(prepClosure(t, types.VoidTypeDescriptor), nil); err == nil {
		t.Error("nil function: accepted")
	}
}

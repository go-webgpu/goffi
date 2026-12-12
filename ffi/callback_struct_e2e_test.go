// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && (amd64 || arm64)

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// C code from testdata/structtest.c calls Go callbacks with HFAs, a struct
// over 16 bytes, and structs that run out of registers, and with HFA
// results (#144). The C compiler decides where each one is.

type hfaD4 struct{ A, B, C, D float64 }
type hfaF3 struct{ A, B, C float32 }
type bigI64x3 struct{ A, B, C int64 }
type pairI64 struct{ A, B int64 }

func TestCallbackE2E_HFAAndLargeStructArgs(t *testing.T) {
	var gd hfaD4
	var gs hfaF3
	var gb bigI64x3
	var gi int32
	cb := NewCallback(func(d hfaD4, s hfaF3, b bigI64x3, i int32) float64 {
		gd, gs, gb, gi = d, s, b, i
		return d.A + d.B + d.C + d.D + float64(s.A+s.B+s.C) + float64(b.A+b.B+b.C+int64(i))
	})
	var got float64
	callCFunc(t, "cb_call_hfa", types.DoubleTypeDescriptor, unsafe.Pointer(&got),
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}, unsafe.Pointer(&cb))
	if gd != (hfaD4{1.5, 2.5, 3.5, 4.5}) || gs != (hfaF3{0.25, 0.5, 0.75}) || gb != (bigI64x3{10, 20, 30}) || gi != -7 {
		t.Errorf("callback received %+v %+v %+v %d", gd, gs, gb, gi)
	}
	if want := 12 + 1.5 + 53.0; got != want {
		t.Errorf("C got %v, want %v", got, want)
	}
}

// Six doubles leave two V registers, too few for a four-double HFA: it goes
// on the stack, and on arm64 so does the double after it.
func TestCallbackE2E_HFAOnStack(t *testing.T) {
	var got [6]float64
	var gd hfaD4
	var last float64
	cb := NewCallback(func(a, b, c, d, e, f float64, h hfaD4, g float64) float64 {
		got = [6]float64{a, b, c, d, e, f}
		gd, last = h, g
		return a + b + c + d + e + f + h.A + h.B + h.C + h.D + g
	})
	var r float64
	callCFunc(t, "cb_call_hfa_spill", types.DoubleTypeDescriptor, unsafe.Pointer(&r),
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}, unsafe.Pointer(&cb))
	if got != [6]float64{1, 2, 3, 4, 5, 6} || gd != (hfaD4{10, 20, 30, 40}) || last != 7 {
		t.Errorf("callback received %v %+v %v", got, gd, last)
	}
	if r != 128 {
		t.Errorf("C got %v, want 128", r)
	}
}

// Seven integers leave one X register, too few for a 16-byte struct: it goes
// on the stack, and on arm64 so does the int32 after it.
func TestCallbackE2E_StructOnStack(t *testing.T) {
	var ints [7]int64
	var gp pairI64
	var last int32
	cb := NewCallback(func(a, b, c, d, e, f, g int64, p pairI64, h int32) int64 {
		ints = [7]int64{a, b, c, d, e, f, g}
		gp, last = p, h
		return a + b + c + d + e + f + g + p.A + p.B + int64(h)
	})
	var r int64
	callCFunc(t, "cb_call_struct_spill", types.SInt64TypeDescriptor, unsafe.Pointer(&r),
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}, unsafe.Pointer(&cb))
	if ints != [7]int64{1, 2, 3, 4, 5, 6, 7} || gp != (pairI64{100, 200}) || last != 8 {
		t.Errorf("callback received %v %+v %d", ints, gp, last)
	}
	if r != 336 {
		t.Errorf("C got %d, want 336", r)
	}
}

func TestCallbackE2E_HFAResults(t *testing.T) {
	cb := NewCallback(func(x float64) hfaD4 { return hfaD4{x, x * 2, x * 3, -x} })
	x := 1.25
	got := cbStructReturn[hfaD4](t, "cb_ret_hfa_d4", cb, types.DoubleTypeDescriptor, unsafe.Pointer(&x))
	if want := (hfaD4{1.25, 2.5, 3.75, -1.25}); got != want {
		t.Errorf("C got %+v, want %+v", got, want)
	}

	cb2 := NewCallback(func(x float32) hfaF3 { return hfaF3{x, x + 1, x * 4} })
	y := float32(0.5)
	got2 := cbStructReturn[hfaF3](t, "cb_ret_hfa_f3", cb2, types.FloatTypeDescriptor, unsafe.Pointer(&y))
	if want := (hfaF3{0.5, 1.5, 2}); got2 != want {
		t.Errorf("C got %+v, want %+v", got2, want)
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && (amd64 || arm64)

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// C code from testdata/structtest.c calls Go callbacks that return structs
// and stores what it got, so the C compiler decides which registers, or
// which buffer, the result must come back in (#144): on amd64 RAX, RDX, XMM0
// and XMM1 by eightbyte class or a buffer whose address comes in RDI; on
// arm64 V0-V3 for an HFA, X0 and X1, or a buffer whose address comes in X8.

// cbStructReturn has C call cb with arg through the function name and
// returns the struct C stored.
func cbStructReturn[T any](t *testing.T, name string, cb uintptr, argType *types.TypeDescriptor, arg unsafe.Pointer) T {
	t.Helper()
	var out T
	outp := unsafe.Pointer(&out)
	argTypes := []*types.TypeDescriptor{types.PointerTypeDescriptor}
	args := []unsafe.Pointer{unsafe.Pointer(&cb)}
	if argType != nil {
		argTypes = append(argTypes, argType)
		args = append(args, arg)
	}
	argTypes = append(argTypes, types.PointerTypeDescriptor)
	args = append(args, unsafe.Pointer(&outp))
	callCFunc(t, name, types.VoidTypeDescriptor, nil, argTypes, args...)
	return out
}

func TestCallbackE2E_StructReturn(t *testing.T) {
	type i32x2 struct{ A, B int32 }
	type i64x2 struct{ A, B int64 }
	type f64x2 struct{ A, B float64 }
	type f32x3 struct{ A, B, C float32 }
	type i64f64 struct {
		A int64
		B float64
	}
	type f64i64 struct {
		A float64
		B int64
	}
	type f32i32f64 struct {
		A float32
		B int32
		C float64
	}
	type u8x3 struct{ A, B, C uint8 }

	i32, i64, f32, f64 := int32(7), int64(7), float32(7), 7.0

	t.Run("int32 pair", func(t *testing.T) {
		cb := NewCallback(func(x int32) i32x2 { return i32x2{x, -x * 3} })
		got := cbStructReturn[i32x2](t, "cb_ret_i32x2", cb, types.SInt32TypeDescriptor, unsafe.Pointer(&i32))
		if want := (i32x2{7, -21}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("int64 pair", func(t *testing.T) {
		cb := NewCallback(func(x int64) i64x2 { return i64x2{x << 40, -x} })
		got := cbStructReturn[i64x2](t, "cb_ret_i64x2", cb, types.SInt64TypeDescriptor, unsafe.Pointer(&i64))
		if want := (i64x2{7 << 40, -7}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("double pair", func(t *testing.T) {
		cb := NewCallback(func(x float64) f64x2 { return f64x2{x / 2, x * 3} })
		got := cbStructReturn[f64x2](t, "cb_ret_f64x2", cb, types.DoubleTypeDescriptor, unsafe.Pointer(&f64))
		if want := (f64x2{3.5, 21}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("three floats", func(t *testing.T) {
		cb := NewCallback(func(x float32) f32x3 { return f32x3{x, x + 0.5, -x} })
		got := cbStructReturn[f32x3](t, "cb_ret_f32x3", cb, types.FloatTypeDescriptor, unsafe.Pointer(&f32))
		if want := (f32x3{7, 7.5, -7}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("int64 then double", func(t *testing.T) {
		cb := NewCallback(func(x int64) i64f64 { return i64f64{x * 11, float64(x) / 4} })
		got := cbStructReturn[i64f64](t, "cb_ret_i64_f64", cb, types.SInt64TypeDescriptor, unsafe.Pointer(&i64))
		if want := (i64f64{77, 1.75}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("double then int64", func(t *testing.T) {
		cb := NewCallback(func(x int64) f64i64 { return f64i64{float64(x) / 4, x * 11} })
		got := cbStructReturn[f64i64](t, "cb_ret_f64_i64", cb, types.SInt64TypeDescriptor, unsafe.Pointer(&i64))
		if want := (f64i64{1.75, 77}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("float, int32 and double", func(t *testing.T) {
		cb := NewCallback(func(x int64) f32i32f64 { return f32i32f64{0.25, int32(x) * -5, 1e10} })
		got := cbStructReturn[f32i32f64](t, "cb_ret_f32_i32_f64", cb, types.SInt64TypeDescriptor, unsafe.Pointer(&i64))
		if want := (f32i32f64{0.25, -35, 1e10}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
	t.Run("three bytes", func(t *testing.T) {
		cb := NewCallback(func(x int64) u8x3 { return u8x3{uint8(x), 200, 0xff} })
		got := cbStructReturn[u8x3](t, "cb_ret_u8x3", cb, types.SInt64TypeDescriptor, unsafe.Pointer(&i64))
		if want := (u8x3{7, 200, 0xff}); got != want {
			t.Errorf("C got %+v, want %+v", got, want)
		}
	})
}

// A struct over 16 bytes comes back through a buffer whose address the C
// caller passes in RDI on amd64, where the callback's own arguments then
// start at RSI and its sixth integer argument is on the stack, and in X8 on
// arm64, which takes no argument register.
func TestCallbackE2E_StructReturnInMemory(t *testing.T) {
	type i64x3 struct{ A, B, C int64 }
	var args [6]int64
	cb := NewCallback(func(a, b, c, d, e, f int64) i64x3 {
		args = [6]int64{a, b, c, d, e, f}
		return i64x3{a + b, c * d, e - f}
	})
	got := cbStructReturn[i64x3](t, "cb_ret_i64x3", cb, nil, nil)
	if args != [6]int64{1, 2, 3, 4, 5, 6} {
		t.Errorf("callback received %v, want [1 2 3 4 5 6]", args)
	}
	if want := (i64x3{3, 12, -1}); got != want {
		t.Errorf("C got %+v, want %+v", got, want)
	}

	type mix40 struct {
		A float64
		B int32
		C float32
		D int64
		E uint8
		F float64
	}
	var gotX int64
	var gotY float64
	cb2 := NewCallback(func(x int64, y float64) mix40 {
		gotX, gotY = x, y
		return mix40{y, int32(x), 0.5, -x, 9, y * y}
	})
	x, y := int64(-3), 1.5
	var out mix40
	outp := unsafe.Pointer(&out)
	callCFunc(t, "cb_ret_mix40", types.VoidTypeDescriptor, nil,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.SInt64TypeDescriptor,
			types.DoubleTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&cb2), unsafe.Pointer(&x), unsafe.Pointer(&y), unsafe.Pointer(&outp))
	if gotX != x || gotY != y {
		t.Errorf("callback received (%d, %v), want (%d, %v)", gotX, gotY, x, y)
	}
	if want := (mix40{1.5, -3, 0.5, 3, 9, 2.25}); out != want {
		t.Errorf("C got %+v, want %+v", out, want)
	}
}

// C has no empty struct, so an empty struct result is refused.
func TestNewCallback_RejectsEmptyStructReturn(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("NewCallback accepted a callback returning struct{}")
		}
	}()
	NewCallback(func() struct{} { return struct{}{} })
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || windows) && (amd64 || arm64)

package ffi

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// Calls with more stack arguments than the 56 bytes arm64's call path used to
// copy. The C functions in testdata/structtest.c weight every argument by its
// position, so one placed at the wrong offset changes the result.

func TestStackArgs_Int64x40(t *testing.T) {
	var in [40]int64
	args := make([]unsafe.Pointer, len(in))
	var want int64
	for i := range in {
		in[i] = int64(i+1)*1_000_003 - 7
		args[i] = unsafe.Pointer(&in[i])
		want += int64(i+1) * in[i]
	}
	var got int64
	if err := callStackFunc(t, "stack_i64x40", types.SInt64TypeDescriptor, unsafe.Pointer(&got),
		repeatType(types.SInt64TypeDescriptor, len(in)), args); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("stack_i64x40 = %d, want %d", got, want)
	}
}

func TestStackArgs_MixedPast56(t *testing.T) {
	var (
		r       [8]int64
		d       [8]float64
		a       = int8(-5)
		b       = int16(-300)
		c       = int32(70000)
		f       = float32(0.5)
		dd      = 2.25
		p       = struct{ A, B int64 }{-11, 13}
		e       = int8(9)
		g       = uint16(65000)
		h       = -1.75
		i64     = int64(1) << 40
		args    []unsafe.Pointer
		argType []*types.TypeDescriptor
	)
	want := 0.0
	for k := range r {
		r[k] = int64(k*k + 1)
		args = append(args, unsafe.Pointer(&r[k]))
		argType = append(argType, types.SInt64TypeDescriptor)
		want += float64(k+1) * float64(r[k])
	}
	for k := range d {
		d[k] = float64(k) + 0.125
		args = append(args, unsafe.Pointer(&d[k]))
		argType = append(argType, types.DoubleTypeDescriptor)
		want += float64(k+1) * d[k]
	}
	pair := &types.TypeDescriptor{Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}}
	args = append(args, unsafe.Pointer(&a), unsafe.Pointer(&b), unsafe.Pointer(&c), unsafe.Pointer(&f),
		unsafe.Pointer(&dd), unsafe.Pointer(&p), unsafe.Pointer(&e), unsafe.Pointer(&g),
		unsafe.Pointer(&h), unsafe.Pointer(&i64))
	argType = append(argType, types.SInt8TypeDescriptor, types.SInt16TypeDescriptor, types.SInt32TypeDescriptor,
		types.FloatTypeDescriptor, types.DoubleTypeDescriptor, pair, types.SInt8TypeDescriptor,
		types.UInt16TypeDescriptor, types.DoubleTypeDescriptor, types.SInt64TypeDescriptor)
	want += 9*float64(a) + 10*float64(b) + 11*float64(c) + 12*float64(f) + 13*dd +
		14*float64(p.A) + 15*float64(p.B) + 16*float64(e) + 17*float64(g) + 18*h + 19*float64(i64)

	var got float64
	if err := callStackFunc(t, "stack_mix_past56", types.DoubleTypeDescriptor, unsafe.Pointer(&got),
		argType, args); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("stack_mix_past56 = %v, want %v", got, want)
	}
}

// 8000 variadic int64: about 64000 bytes of stack, near the 64 KiB the call
// paths support. On Windows the thread stack grows through a guard page, so
// this also checks that the area is touched one page at a time.
func TestStackArgs_ManyVariadic(t *testing.T) {
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		t.Skip("Win64 calls support 42 argument slots")
	}
	requireStructLib(t)
	sym, err := GetSymbol(structTestLib, "va_sum_i64")
	if err != nil {
		t.Fatal(err)
	}
	const n = 8000
	vals := make([]int64, n)
	argTypes := make([]*types.TypeDescriptor, 0, n+1)
	args := make([]unsafe.Pointer, 0, n+1)
	count := int32(n)
	argTypes = append(argTypes, types.SInt32TypeDescriptor)
	args = append(args, unsafe.Pointer(&count))
	var want int64
	for i := range vals {
		vals[i] = int64(i)*31 - 4000
		argTypes = append(argTypes, types.SInt64TypeDescriptor)
		args = append(args, unsafe.Pointer(&vals[i]))
		want += int64(i+1) * vals[i]
	}
	var cif types.CallInterface
	if err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, types.SInt64TypeDescriptor, argTypes); err != nil {
		t.Fatal(err)
	}
	var got int64
	if _, err := CallFunction(&cif, sym, unsafe.Pointer(&got), args); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("va_sum_i64(%d, ...) = %d, want %d", n, got, want)
	}
}

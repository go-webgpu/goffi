// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd || netbsd)

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// The System V amd64 call path keeps placements on its stack for at most 16
// arguments and places larger calls in a second pass. These C-backed tests
// exercise that second pass with 17 arguments, including a 16-byte struct and
// a hidden result pointer, and check that no call count allocates.

func manyArgCIF(t *testing.T, name string, ret *types.TypeDescriptor, argTypes []*types.TypeDescriptor) (unsafe.Pointer, *types.CallInterface) {
	t.Helper()
	requireStructLib(t)
	fn, err := GetSymbol(structTestLib, name)
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, ret, argTypes); err != nil {
		t.Fatal(err)
	}
	return fn, &cif
}

func TestStackArgs_SeventeenDoubles(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	var in [17]float64
	argTypes := make([]*types.TypeDescriptor, len(in))
	args := make([]unsafe.Pointer, len(in))
	var want float64
	for i := range in {
		in[i] = float64(i + 1)
		argTypes[i] = types.DoubleTypeDescriptor
		args[i] = unsafe.Pointer(&in[i])
		want += float64(i+1) * in[i]
	}
	fn, cif := manyArgCIF(t, "stack_f64x17", types.DoubleTypeDescriptor, argTypes)

	var got float64
	if _, err := CallFunction(cif, fn, unsafe.Pointer(&got), args); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("stack_f64x17 = %v, want %v", got, want)
	}

	var callErr error
	allocs := testing.AllocsPerRun(100, func() {
		_, callErr = CallFunction(cif, fn, unsafe.Pointer(&got), args)
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if allocs != 0 {
		t.Errorf("stack_f64x17 allocated %.0f times per call, want 0", allocs)
	}
}

func TestStackArgs_SeventeenWithStruct(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	s16 := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}}
	type pair struct{ A, B int64 }
	s := pair{A: 100, B: 7}

	var in [16]float64
	argTypes := make([]*types.TypeDescriptor, 0, 1+len(in))
	args := make([]unsafe.Pointer, 0, 1+len(in))
	argTypes = append(argTypes, s16)
	args = append(args, unsafe.Pointer(&s))
	want := float64(s.A) + 2*float64(s.B)
	for i := range in {
		in[i] = float64(i + 1)
		argTypes = append(argTypes, types.DoubleTypeDescriptor)
		args = append(args, unsafe.Pointer(&in[i]))
		want += float64(i+3) * in[i]
	}
	fn, cif := manyArgCIF(t, "stack_s16_f64x16", types.DoubleTypeDescriptor, argTypes)
	var got float64
	if _, err := CallFunction(cif, fn, unsafe.Pointer(&got), args); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("stack_s16_f64x16 = %v, want %v", got, want)
	}
}

func TestStackArgs_SeventeenIntsWithSret(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	var in [17]int64
	argTypes := make([]*types.TypeDescriptor, len(in))
	args := make([]unsafe.Pointer, len(in))
	for i := range in {
		in[i] = int64(i + 1)
		argTypes[i] = types.SInt64TypeDescriptor
		args[i] = unsafe.Pointer(&in[i])
	}
	s24 := &types.TypeDescriptor{Kind: types.StructType, Size: 24, Alignment: 8,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}}
	fn, cif := manyArgCIF(t, "stack17_ret_s24", s24, argTypes)

	type tripleGuard struct {
		A, B, C int64
		Guard   uint64
	}
	const sentinel uint64 = 0xEEEEEEEEEEEEEEEE
	out := tripleGuard{Guard: sentinel}
	if _, err := CallFunction(cif, fn, unsafe.Pointer(&out), args); err != nil {
		t.Fatal(err)
	}
	want := tripleGuard{A: in[0] + in[16], B: in[1] + 2*in[16], C: in[2] + 3*in[16], Guard: sentinel}
	if out != want {
		t.Fatalf("stack17_ret_s24 = %+v, want %+v", out, want)
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

type namedBool bool

// A callback's bool argument is the low byte of its register; the C caller
// may leave garbage above it. 0x100 must read as false, 0x101 as true.
func TestCallback_BoolReadsLowByteOnly(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	callIt, err := GetSymbol(structTestLib, "cb_call_bool_dirty")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	var gotA, gotB bool
	var gotNamed namedBool
	cb := NewCallback(func(a bool, b namedBool) int64 {
		gotA, gotNamed = a, b
		gotB = bool(b)
		return 1
	})
	var r int64
	// avalue holds a pointer to the argument: cb is the trampoline address.
	if _, err := CallFunction(&cif, callIt, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&cb)}); err != nil {
		t.Fatal(err)
	}
	if r != 1 || gotA || !gotB || !bool(gotNamed) {
		t.Fatalf("callback got (a=%v, b=%v), want (false, true)", gotA, gotB)
	}
}

// A plain bool argument alone: dirty upper bits must not turn false into true.
func TestCallback_PlainBoolReadsLowByte(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	callIt, err := GetSymbol(structTestLib, "cb_call_bool_dirty")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	var gotA, gotB bool
	cb := NewCallback(func(a, b bool) int64 {
		gotA, gotB = a, b
		return 1
	})
	var r int64
	if _, err := CallFunction(&cif, callIt, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&cb)}); err != nil {
		t.Fatal(err)
	}
	if gotA || !gotB {
		t.Fatalf("callback got (%v, %v) from words (0x100, 0x101), want (false, true)", gotA, gotB)
	}
}

// namedPointerTarget gives the named-pointer test a real, static address.
var namedPointerTarget int64

// A named unsafe.Pointer argument type reaches the callback unchanged.
func TestCallback_NamedUnsafePointerArgument(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	callIt, err := GetSymbol(structTestLib, "cb_call_ptr")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	type handle unsafe.Pointer
	var got handle
	cb := NewCallback(func(h handle) int64 {
		got = h
		return 1
	})
	want := unsafe.Pointer(&namedPointerTarget)
	var r int64
	if _, err := CallFunction(&cif, callIt, unsafe.Pointer(&r),
		[]unsafe.Pointer{unsafe.Pointer(&cb), unsafe.Pointer(&want)}); err != nil {
		t.Fatal(err)
	}
	if unsafe.Pointer(got) != want {
		t.Fatalf("callback got %p, want %p", unsafe.Pointer(got), want)
	}
}

// A named pointer argument type (type P *T) reaches the callback as P, not as
// the unnamed *T that reflect.NewAt would produce.
func TestCallback_NamedPointerArgument(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	callIt, err := GetSymbol(structTestLib, "cb_call_ptr")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	type intPtr *int64
	var got intPtr
	cb := NewCallback(func(p intPtr) int64 {
		got = p
		return 1
	})
	want := unsafe.Pointer(&namedPointerTarget)
	var r int64
	if _, err := CallFunction(&cif, callIt, unsafe.Pointer(&r),
		[]unsafe.Pointer{unsafe.Pointer(&cb), unsafe.Pointer(&want)}); err != nil {
		t.Fatal(err)
	}
	if unsafe.Pointer(got) != want {
		t.Fatalf("callback got %p, want %p", unsafe.Pointer(got), want)
	}
}

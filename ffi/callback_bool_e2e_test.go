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

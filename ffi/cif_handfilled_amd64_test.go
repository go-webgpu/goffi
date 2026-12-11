// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && amd64 && !android && !goffi_static

package ffi

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// A CallInterface filled in by hand skips PrepareCallInterface; a size near
// the top of uintptr must still be an error, not an index-out-of-range panic.
func TestCallFunction_HandFilledHugeArgumentIsAnError(t *testing.T) {
	requireStructLib(t)
	fn, err := GetSymbol(structTestLib, "take_struct_16")
	if err != nil {
		t.Fatal(err)
	}
	huge := &types.TypeDescriptor{Kind: types.StructType, Size: ^uintptr(0) - 6, Alignment: 8}
	cif := types.CallInterface{Convention: types.DefaultConvention(), ArgCount: 1,
		ArgTypes: []*types.TypeDescriptor{huge}, ReturnType: types.VoidTypeDescriptor}
	var x [64]byte
	if _, err := CallFunction(&cif, fn, nil, []unsafe.Pointer{unsafe.Pointer(&x)}); err == nil {
		t.Fatal("CallFunction with a hand-filled huge argument returned no error")
	}
}

// The same for the result: with a nil rvalue CallFunction allocates the
// struct-result memory itself, and make panicked on a hand-filled huge size.
func TestCallFunction_HandFilledHugeResultIsAnError(t *testing.T) {
	requireStructLib(t)
	fn, err := GetSymbol(structTestLib, "take_struct_16")
	if err != nil {
		t.Fatal(err)
	}
	huge := &types.TypeDescriptor{Kind: types.StructType, Size: ^uintptr(0) - 6, Alignment: 8}
	cif := types.CallInterface{Convention: types.DefaultConvention(), ReturnType: huge}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("CallFunction panicked: %v", r)
		}
	}()
	var tv *TypeValidationError
	if _, err := CallFunction(&cif, fn, nil, nil); !errors.As(err, &tv) {
		t.Fatalf("CallFunction = %v, want *TypeValidationError", err)
	}
}

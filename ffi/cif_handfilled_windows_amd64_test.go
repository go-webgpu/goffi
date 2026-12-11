// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows && amd64 && !goffi_static

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// A CallInterface filled in by hand skips PrepareCallInterface's size check.
// A huge struct argument, passed by reference on Win64, made the copy's make
// panic with "makeslice: len out of range".
func TestCallFunction_HandFilledHugeArgumentIsAnErrorWin64(t *testing.T) {
	lib, err := LoadLibrary("kernel32.dll")
	if err != nil {
		t.Fatal(err)
	}
	fn, err := GetSymbol(lib, "lstrlenA")
	if err != nil {
		t.Fatal(err)
	}
	huge := &types.TypeDescriptor{Kind: types.StructType, Size: ^uintptr(0) - 6, Alignment: 8}
	cif := types.CallInterface{Convention: types.DefaultConvention(), ArgCount: 1,
		ArgTypes: []*types.TypeDescriptor{huge}, ReturnType: types.SInt32TypeDescriptor}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("CallFunction panicked: %v", r)
		}
	}()
	var x [64]byte
	var n int32
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&n), []unsafe.Pointer{unsafe.Pointer(&x)}); err == nil {
		t.Fatal("CallFunction with a hand-filled huge argument returned no error")
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || windows) && arm64

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestCallDoesNotAllocate checks that a call through a prepared
// CallInterface, with avalue built once, makes no heap allocation on arm64
// (issue #124: the argument layout was allocated on every call).
func TestCallDoesNotAllocate(t *testing.T) {
	handle, err := LoadLibrary(systemLibC(t))
	if err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	defer FreeLibrary(handle)

	symbol := func(name string) unsafe.Pointer {
		sym, err := GetSymbol(handle, name)
		if err != nil {
			t.Fatalf("GetSymbol(%s): %v", name, err)
		}
		return sym
	}
	prepare := func(ret *types.TypeDescriptor, args ...*types.TypeDescriptor) *types.CallInterface {
		cif := &types.CallInterface{}
		if err := PrepareCallInterface(cif, systemConvention(), ret, args); err != nil {
			t.Fatalf("PrepareCallInterface: %v", err)
		}
		return cif
	}

	t.Run("abs", func(t *testing.T) {
		fn := symbol("abs")
		cif := prepare(types.SInt32TypeDescriptor, types.SInt32TypeDescriptor)
		var result int32
		arg := int32(-42)
		avalue := []unsafe.Pointer{unsafe.Pointer(&arg)}
		allocs := testing.AllocsPerRun(100, func() {
			if _, err := CallFunction(cif, fn, unsafe.Pointer(&result), avalue); err != nil {
				t.Fatalf("abs: %v", err)
			}
		})
		if result != 42 {
			t.Errorf("abs(-42) = %d, want 42", result)
		}
		if allocs != 0 {
			t.Errorf("abs: %v allocations per call, want 0", allocs)
		}
	})

	t.Run("memcmp", func(t *testing.T) {
		fn := symbol("memcmp")
		cif := prepare(types.SInt32TypeDescriptor,
			types.PointerTypeDescriptor, types.PointerTypeDescriptor, types.UInt64TypeDescriptor)
		var result int32
		a, b := []byte("goffi"), []byte("goffj")
		pa, pb := unsafe.Pointer(&a[0]), unsafe.Pointer(&b[0])
		n := uint64(len(a))
		avalue := []unsafe.Pointer{unsafe.Pointer(&pa), unsafe.Pointer(&pb), unsafe.Pointer(&n)}
		allocs := testing.AllocsPerRun(100, func() {
			if _, err := CallFunction(cif, fn, unsafe.Pointer(&result), avalue); err != nil {
				t.Fatalf("memcmp: %v", err)
			}
		})
		if result >= 0 {
			t.Errorf("memcmp(%q, %q) = %d, want < 0", a, b, result)
		}
		if allocs != 0 {
			t.Errorf("memcmp: %v allocations per call, want 0", allocs)
		}
	})
}

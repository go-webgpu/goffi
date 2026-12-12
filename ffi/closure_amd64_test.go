// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && amd64

package ffi

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// Closures called through goffi itself, so these run without a C compiler.

// callClosure calls fn, a closure of cif, with args through CallFunction.
func callClosure(t *testing.T, cif *types.CallInterface, fn uintptr, ret unsafe.Pointer, args ...unsafe.Pointer) {
	t.Helper()
	if _, err := CallFunction(cif, *(*unsafe.Pointer)(unsafe.Pointer(&fn)), ret, args); err != nil {
		t.Fatal(err)
	}
}

// Every integer result is extended to 64 bits by its own type, whatever the
// closure wrote above its bytes.
func TestNewClosure_IntegerResultsAreExtended(t *testing.T) {
	tests := []struct {
		name string
		typ  *types.TypeDescriptor
		want uint64
	}{
		{"int8", types.SInt8TypeDescriptor, 0xFFFF_FFFF_FFFF_FF80},
		{"uint8", types.UInt8TypeDescriptor, 0x80},
		{"int16", types.SInt16TypeDescriptor, 0xFFFF_FFFF_FFFF_8080},
		{"uint16", types.UInt16TypeDescriptor, 0x8080},
		{"int32", types.SInt32TypeDescriptor, 0xFFFF_FFFF_8080_8080},
		{"uint32", types.UInt32TypeDescriptor, 0x8080_8080},
		{"int64", types.SInt64TypeDescriptor, 0x8080_8080_8080_8080},
		{"pointer", types.PointerTypeDescriptor, 0x8080_8080_8080_8080},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cif := prepClosure(t, tt.typ)
			fn, err := NewClosure(cif, func(ret unsafe.Pointer, _ []unsafe.Pointer) {
				*(*uint64)(ret) = 0x8080_8080_8080_8080
			})
			if err != nil {
				t.Fatal(err)
			}
			// Read the whole result register: the callee's extension is
			// what is checked, so the caller must not truncate it.
			wide := *cif
			wide.ReturnType = types.UInt64TypeDescriptor
			var got uint64
			callClosure(t, &wide, fn, unsafe.Pointer(&got))
			if got != tt.want {
				t.Errorf("result register = %#x, want %#x", got, tt.want)
			}
		})
	}
}

func TestNewClosure_VoidResult(t *testing.T) {
	var got int32
	cif := prepClosure(t, types.VoidTypeDescriptor, types.SInt32TypeDescriptor)
	fn, err := NewClosure(cif, func(_ unsafe.Pointer, args []unsafe.Pointer) {
		got = *(*int32)(args[0])
	})
	if err != nil {
		t.Fatal(err)
	}
	x := int32(-42)
	callClosure(t, cif, fn, nil, unsafe.Pointer(&x))
	if got != -42 {
		t.Errorf("closure received %d, want -42", got)
	}
}

func TestNewClosure_RejectsBadCallInterface(t *testing.T) {
	nop := func(unsafe.Pointer, []unsafe.Pointer) {}
	var invalid *InvalidCallInterfaceError

	win := *prepClosure(t, types.VoidTypeDescriptor)
	win.Convention = types.WindowsCallingConvention
	_, err := NewClosure(&win, nop)
	var conv *CallingConventionError
	if !errors.As(err, &conv) {
		t.Errorf("Windows convention: got %v, want a CallingConventionError", err)
	}

	nilArg := *prepClosure(t, types.VoidTypeDescriptor, types.SInt32TypeDescriptor)
	nilArg.ArgTypes = []*types.TypeDescriptor{nil}
	if _, err := NewClosure(&nilArg, nop); !errors.As(err, &invalid) || invalid.Index != 0 {
		t.Errorf("nil argument type: got %v, want an InvalidCallInterfaceError at index 0", err)
	}

	// More stack words than the trampoline copies: integers past the six
	// registers each take one. PrepareCallInterface refuses as many, so the
	// list is swapped in afterwards.
	args := make([]*types.TypeDescriptor, 6+callbackMaxStackWords+1)
	for i := range args {
		args[i] = types.SInt64TypeDescriptor
	}
	long := *prepClosure(t, types.VoidTypeDescriptor, types.SInt64TypeDescriptor)
	long.ArgTypes = args
	if _, err := NewClosure(&long, nop); !errors.As(err, &invalid) {
		t.Errorf("%d stack words: got %v, want an InvalidCallInterfaceError", callbackMaxStackWords+1, err)
	}
}

func TestNewClosure_LimitReached(t *testing.T) {
	callbacks.mu.Lock()
	saved := callbacks.count
	callbacks.count = maxCallbacks
	callbacks.mu.Unlock()
	t.Cleanup(func() {
		callbacks.mu.Lock()
		callbacks.count = saved
		callbacks.mu.Unlock()
	})

	_, err := NewClosure(prepClosure(t, types.VoidTypeDescriptor), func(unsafe.Pointer, []unsafe.Pointer) {})
	var invalid *InvalidCallInterfaceError
	if !errors.As(err, &invalid) {
		t.Errorf("at the limit: got %v, want an InvalidCallInterfaceError", err)
	}
}

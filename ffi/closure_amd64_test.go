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

func TestNewClosure_RejectsTooManyStackWords(t *testing.T) {
	nop := func(unsafe.Pointer, []unsafe.Pointer) {}
	var invalid *InvalidCallInterfaceError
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

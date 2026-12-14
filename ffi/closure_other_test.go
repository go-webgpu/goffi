// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !((linux || darwin || freebsd || netbsd) && amd64) && !(((linux && !android) || darwin || freebsd || netbsd) && arm64)

package ffi

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

func TestNewClosure_Unsupported(t *testing.T) {
	cif := new(types.CallInterface)
	if err := PrepareCallInterface(cif, types.DefaultCall, types.VoidTypeDescriptor, nil); err != nil {
		t.Fatal(err)
	}
	fn, err := NewClosure(cif, func(unsafe.Pointer, []unsafe.Pointer) {})
	if fn != 0 || !errors.Is(err, ErrClosureUnsupported) {
		t.Errorf("NewClosure = %#x, %v; want 0, ErrClosureUnsupported", fn, err)
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64

package ffi

import (
	"errors"
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// TestPrepareCallInterface_Arm64StackLimit checks the 64 KiB stack bound on
// the prepare path: eight int64 arguments take the GP registers and 8192 more
// fill the stack area; the next one needs 8 bytes past it and is rejected
// with ErrTooManyArguments, never truncated.
func TestPrepareCallInterface_Arm64StackLimit(t *testing.T) {
	i64 := types.SInt64TypeDescriptor
	mk := func(n int) []*types.TypeDescriptor {
		args := make([]*types.TypeDescriptor, n)
		for i := range args {
			args[i] = i64
		}
		return args
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, mk(8+8192)); err != nil {
		t.Fatalf("8 + 8192 int64 arguments (64 KiB of stack): %v", err)
	}
	err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, mk(8+8193))
	if !errors.Is(err, ErrTooManyArguments) {
		t.Errorf("8 + 8193 int64 arguments: err = %v, want ErrTooManyArguments", err)
	}
}

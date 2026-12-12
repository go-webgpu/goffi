// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (amd64 || arm64) && (linux || darwin || freebsd || windows)

package ffi

import (
	"errors"
	"runtime"
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// A CallInterface reused for a non-variadic function after
// PrepareVariadicCallInterface kept the old FixedArgCount. On Apple arm64 the
// second argument of a plain f(a, b) then went on the stack instead of X1.
func TestPrepareCallInterface_ResetsFixedArgCount(t *testing.T) {
	i64 := types.SInt64TypeDescriptor
	var cif types.CallInterface
	if err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64,
		[]*types.TypeDescriptor{i64, i64}); err != nil {
		t.Fatal(err)
	}
	if cif.FixedArgCount != 1 {
		t.Fatalf("FixedArgCount = %d after PrepareVariadicCallInterface(1), want 1", cif.FixedArgCount)
	}
	if err := PrepareCallInterface(&cif, types.DefaultCall, i64, []*types.TypeDescriptor{i64, i64}); err != nil {
		t.Fatal(err)
	}
	if cif.FixedArgCount != 0 {
		t.Errorf("FixedArgCount = %d after PrepareCallInterface, want 0", cif.FixedArgCount)
	}
}

// On Apple arm64 every variadic argument goes on the stack.
// PrepareVariadicCallInterface checked the stack before it set
// FixedArgCount, so with the non-variadic layout it accepted variadic calls
// that did not fit, and every CallFunction then failed. With 1 fixed int64,
// 8192 variadic int64 take the whole 64 KiB the call path copies; 8193 don't
// fit there, while elsewhere 7 of them go in registers. Win64 has its own
// 42-slot limit, so other platforms check 1 fixed and 8 variadic.
func TestPrepareVariadicCallInterface_ChecksVariadicStack(t *testing.T) {
	i64 := types.SInt64TypeDescriptor
	var cif types.CallInterface
	if runtime.GOARCH != "arm64" || (runtime.GOOS != "darwin" && runtime.GOOS != "ios") {
		args := []*types.TypeDescriptor{i64, i64, i64, i64, i64, i64, i64, i64, i64}
		if err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64, args); err != nil {
			t.Errorf("1 fixed + 8 variadic int64: %v", err)
		}
		return
	}
	args := make([]*types.TypeDescriptor, 1+8193)
	for i := range args {
		args[i] = i64
	}
	if err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64, args); !errors.Is(err, ErrTooManyArguments) {
		t.Errorf("1 fixed + 8193 variadic int64: err = %v, want ErrTooManyArguments", err)
	}
	if err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64, args[:1+8192]); err != nil {
		t.Errorf("1 fixed + 8192 variadic int64: %v", err)
	}
}

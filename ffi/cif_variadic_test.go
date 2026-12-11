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

// On Apple arm64 every variadic argument goes on the stack, and the call path
// copies 7 stack words. PrepareVariadicCallInterface checked the stack before
// it set FixedArgCount, so with the non-variadic layout: 1 fixed and 8
// variadic int64 (64 bytes of stack) were accepted, and every CallFunction
// then failed. Elsewhere all 9 fit in registers and on the stack.
func TestPrepareVariadicCallInterface_ChecksVariadicStack(t *testing.T) {
	i64 := types.SInt64TypeDescriptor
	args := []*types.TypeDescriptor{i64, i64, i64, i64, i64, i64, i64, i64, i64}
	var cif types.CallInterface
	err := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64, args)
	if runtime.GOARCH == "arm64" && (runtime.GOOS == "darwin" || runtime.GOOS == "ios") {
		if !errors.Is(err, ErrTooManyArguments) {
			t.Errorf("1 fixed + 8 variadic int64: err = %v, want ErrTooManyArguments", err)
		}
		// 7 variadic words fit.
		if err7 := PrepareVariadicCallInterface(&cif, types.DefaultCall, 1, i64, args[:8]); err7 != nil {
			t.Errorf("1 fixed + 7 variadic int64: %v", err7)
		}
		return
	}
	if err != nil {
		t.Errorf("1 fixed + 8 variadic int64: %v", err)
	}
}

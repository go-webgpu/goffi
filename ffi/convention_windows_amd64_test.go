// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows && amd64

package ffi

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

func msvcrtSnprintf(t *testing.T) unsafe.Pointer {
	t.Helper()
	crt, err := LoadLibrary("msvcrt.dll")
	if err != nil {
		t.Fatal(err)
	}
	fn, err := GetSymbol(crt, "_snprintf")
	if err != nil {
		t.Fatal(err)
	}
	return fn
}

// callSnprintf calls _snprintf(buf, size, fmt, n int64/double values...) with conv.
func callSnprintf(t *testing.T, conv types.CallingConvention, nvar int, doubles bool) (string, string, error) {
	t.Helper()
	fn := msvcrtSnprintf(t)
	argTypes := []*types.TypeDescriptor{types.PointerTypeDescriptor, types.UInt64TypeDescriptor, types.PointerTypeDescriptor}
	buf := make([]byte, 4096)
	bufPtr := unsafe.Pointer(&buf[0])
	size := uint64(len(buf))
	var format, want strings.Builder
	ints := make([]int64, nvar)
	dbls := make([]float64, nvar)
	avalue := []unsafe.Pointer{unsafe.Pointer(&bufPtr), unsafe.Pointer(&size), nil}
	for i := 0; i < nvar; i++ {
		if doubles && i%2 == 1 {
			dbls[i] = float64(i) + 0.5
			argTypes = append(argTypes, types.DoubleTypeDescriptor)
			avalue = append(avalue, unsafe.Pointer(&dbls[i]))
			format.WriteString("%.1f,")
			fmt.Fprintf(&want, "%.1f,", dbls[i])
		} else {
			ints[i] = int64(1000 + i)
			argTypes = append(argTypes, types.SInt64TypeDescriptor)
			avalue = append(avalue, unsafe.Pointer(&ints[i]))
			format.WriteString("%I64d,")
			fmt.Fprintf(&want, "%d,", ints[i])
		}
	}
	cfmt := append([]byte(format.String()), 0)
	fmtPtr := unsafe.Pointer(&cfmt[0])
	avalue[2] = unsafe.Pointer(&fmtPtr)
	var cif types.CallInterface
	if err := PrepareVariadicCallInterface(&cif, conv, 3, types.SInt32TypeDescriptor, argTypes); err != nil {
		return "", want.String(), err
	}
	var n int32
	if _, err := CallFunction(&cif, fn, unsafe.Pointer(&n), avalue); err != nil {
		return "", want.String(), err
	}
	if n < 0 {
		t.Fatalf("_snprintf returned %d", n)
	}
	return string(buf[:n]), want.String(), nil
}

// Control: the 42-slot limit holds with real values, ints and doubles mixed.
func TestWindows_42SlotsMixedValues(t *testing.T) {
	for _, nvar := range []int{1, 2, 11, 39} {
		got, want, err := callSnprintf(t, types.DefaultCall, nvar, true)
		if err != nil {
			t.Fatalf("%d variadic args: %v", nvar, err)
		}
		if got != want {
			t.Errorf("%d variadic args:\n got %s\nwant %s", nvar, got, want)
		}
	}
	if _, _, err := callSnprintf(t, types.DefaultCall, 40, true); !errors.Is(err, ErrTooManyArguments) {
		t.Errorf("43 slots: err = %v, want ErrTooManyArguments", err)
	}
}

// types.CDecl is UnixCallingConvention, also on Windows. The Windows amd64
// call path always uses Win64, so PrepareCallInterface must too: it counted
// System V registers for it (6 integer registers + 9 stack slots) and
// classified struct results by System V rules.
func TestWindows_CDeclIsWin64(t *testing.T) {
	// 3 fixed + 13 ints = 16 slots: fits the call path (42).
	got, want, err := callSnprintf(t, types.CDecl, 13, false)
	if err != nil {
		t.Errorf("CDecl, 16 int slots: %v (DefaultCall accepts 42)", err)
	} else if got != want {
		t.Errorf("CDecl, 16 int slots:\n got %s\nwant %s", got, want)
	}

	// 100 by-reference structs: 100 slots, the call path rejects them, so
	// PrepareCallInterface must too (it does for DefaultCall).
	i64 := types.SInt64TypeDescriptor
	s24 := &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{i64, i64, i64}}
	args := make([]*types.TypeDescriptor, 100)
	for i := range args {
		args[i] = s24
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.CDecl, i64, args); !errors.Is(err, ErrTooManyArguments) {
		t.Errorf("CDecl, 100 24-byte structs: PrepareCallInterface = %v, want ErrTooManyArguments", err)
	}

	// A 16-byte struct result: Win64 returns it through a hidden pointer,
	// System V in RAX:RDX.
	var dflt, cdecl types.CallInterface
	if err := PrepareCallInterface(&dflt, types.DefaultCall, s16(), nil); err != nil {
		t.Fatal(err)
	}
	if err := PrepareCallInterface(&cdecl, types.CDecl, s16(), nil); err != nil {
		t.Fatal(err)
	}
	if cdecl.Flags != dflt.Flags || cdecl.Convention != dflt.Convention {
		t.Errorf("CDecl: flags %#x convention %d, DefaultCall: flags %#x convention %d",
			cdecl.Flags, cdecl.Convention, dflt.Flags, dflt.Convention)
	}
}

func s16() *types.TypeDescriptor {
	i64 := types.SInt64TypeDescriptor
	return &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{i64, i64}}
}

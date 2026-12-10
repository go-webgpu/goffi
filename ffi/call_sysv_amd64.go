// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd) && !android

package ffi

import (
	"unsafe"

	archamd64 "github.com/go-webgpu/goffi/internal/arch/amd64"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

// sysvCaller is the System V amd64 implementation, called directly rather
// than through arch.Registry.Caller so that escape analysis sees the call.
var sysvCaller archamd64.Implementation

// escapeSink is never written: alwaysFalse is never set. The assignment in
// escapes is still seen by escape analysis, which is flow-insensitive, and
// makes its argument escape (the internal/abi.Escape idiom).
var escapeSink struct {
	alwaysFalse bool
	p           unsafe.Pointer
}

func escapes(p unsafe.Pointer) {
	if escapeSink.alwaysFalse {
		escapeSink.p = p
	}
}

// executeFunction calls a function through the System V amd64 call path,
// always capturing C errno inside the assembly trampoline.
//
// Escape contract: everything reachable from rvalue, and from the values
// avalue holds, must be heap memory that does not move while C uses it (see
// CallFunctionContext). The interface call this replaces made the whole of
// avalue escape, its backing array included, which cost one allocation per
// call for a slice literal. Only the values need to escape: the backing
// array is read by Go code before the C call and never seen by C. escapes
// marks exactly those ("leaking param content: avalue", "leaking param:
// rvalue" in -gcflags=-m), so a stack slice literal stays on the stack while
// the arguments it points to, and anything stored in them, go to the heap.
func executeFunction(
	cif *types.CallInterface,
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
) (syscallErrno uintptr, err error) {
	for _, p := range avalue {
		escapes(p)
	}
	escapes(rvalue)
	return sysvCaller.Execute(cif, fn, rvalue, avalue, gosyscall.ErrnoFnAddr())
}

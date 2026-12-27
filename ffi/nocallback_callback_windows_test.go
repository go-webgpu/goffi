// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows

package ffi

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestCallFunctionNoCallbackRejectsCallbackWindows is the Windows leg of
// TestCallFunctionNoCallbackRejectsCallback. Here the call goes through
// syscall.SyscallN and the callback through the runtime's callbackasm rather
// than goffi's trampolines; both pass cgocall and cgocallback, where the
// runtime checks the flag. qsort from the system C library calls its
// comparator, a Go callback, so the child must stop with the runtime's message.
func TestCallFunctionNoCallbackRejectsCallbackWindows(t *testing.T) {
	if os.Getenv("GOFFI_NOCALLBACK_CHILD") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestCallFunctionNoCallbackRejectsCallbackWindows$", "-test.count=1")
		cmd.Env = append(os.Environ(), "GOFFI_NOCALLBACK_CHILD=1", structTestLibEnv+"="+structTestLibPath)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "called back into Go") {
			t.Fatalf("child process: %v\n%s", err, out)
		}
		return
	}

	lib, err := LoadLibrary(systemLibC(t))
	if err != nil {
		t.Fatal(err)
	}
	fn, err := GetSymbol(lib, "qsort")
	if err != nil {
		t.Fatal(err)
	}
	cif := new(types.CallInterface)
	if err := PrepareCallInterface(cif, systemConvention(), types.VoidTypeDescriptor, []*types.TypeDescriptor{
		types.PointerTypeDescriptor, types.UInt64TypeDescriptor, types.UInt64TypeDescriptor, types.PointerTypeDescriptor,
	}); err != nil {
		t.Fatal(err)
	}
	cmp := NewCallback(func(a, b uintptr) uintptr { return 0 })
	vals := [2]int32{2, 1}
	base, n, size := unsafe.Pointer(&vals[0]), uint64(len(vals)), uint64(unsafe.Sizeof(vals[0]))
	CallFunctionNoCallback(cif, fn, nil, []unsafe.Pointer{
		unsafe.Pointer(&base), unsafe.Pointer(&n), unsafe.Pointer(&size), unsafe.Pointer(&cmp),
	})
	t.Fatal("the callback ran")
}

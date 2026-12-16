// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit && (linux || darwin || freebsd || windows)

package ffi

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/jit"
	"github.com/go-webgpu/goffi/types"
)

// requireBridges skips the test where no bridges run: on a platform
// without them, or with GOFFI_JIT=0. Everywhere else a bridge that is not
// compiled or does not run fails the test.
func requireBridges(t *testing.T) {
	t.Helper()
	if !jit.Supported || os.Getenv("GOFFI_JIT") == "0" {
		t.Skip("no bridges here")
	}
}

// callBridge makes the call through its bridge alone, never the generic
// path.
func callBridge(t *testing.T, cif *types.CallInterface, fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) syscall.Errno {
	t.Helper()
	p, err := NewPreparedCall(cif)
	if err != nil {
		t.Fatal(err)
	}
	if p.bridge.code == nil {
		t.Fatal("no bridge was compiled")
	}
	errno, ok := p.bridge.call(fn, rvalue, avalue)
	if !ok {
		t.Fatal("the bridge did not run")
	}
	return syscall.Errno(errno)
}

func TestBridgeCalls(t *testing.T) {
	requireBridges(t)
	for _, c := range scalarCalls {
		t.Run(c.name, func(t *testing.T) { c.run(t, callBridge) })
	}
}

func TestBridgeErrno(t *testing.T) {
	requireBridges(t)
	checkErrno(t, callBridge)
}

// A struct argument or result keeps the generic path.
func TestNoBridgeForStructs(t *testing.T) {
	requireBridges(t)
	pair := &types.TypeDescriptor{Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}}
	for _, cif := range []*types.CallInterface{
		prepareCIF(t, -1, pair, types.SInt32TypeDescriptor),
		prepareCIF(t, -1, types.SInt32TypeDescriptor, pair),
	} {
		p, err := NewPreparedCall(cif)
		if err != nil {
			t.Fatal(err)
		}
		if p.bridge.code != nil {
			t.Error("a bridge was compiled for a struct")
		}
	}
}

// TestBridgeCallbackMovesStack makes a call through a bridge whose C
// function calls back into Go, and the callback grows the goroutine stack,
// which moves it. The bridge's frame lives on that stack, so the bridge must
// not touch it after the C call. GODEBUG=efence=1 makes freed stacks fault,
// so a bridge that did would crash the child process.
func TestBridgeCallbackMovesStack(t *testing.T) {
	requireBridges(t)
	if os.Getenv("GOFFI_EFENCE_CHILD") != "1" {
		requireStructLib(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestBridgeCallbackMovesStack$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "GOFFI_EFENCE_CHILD=1", "GODEBUG=efence=1",
			structTestLibEnv+"="+structTestLibPath)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestBridgeCallbackMovesStack") {
			t.Fatalf("child process: %v\n%s", err, out)
		}
		return
	}

	// C calls the callback with 1..10 and returns its result, which the
	// bridge stores after the stack has moved.
	moved := false
	body := func(a8, a9 int64) int64 {
		before := uintptr(unsafe.Pointer(&a8))
		v := grow(2000, a8*100+a9)
		moved = uintptr(unsafe.Pointer(&a8)) != before
		return v
	}
	var cb uintptr
	if runtime.GOOS == "windows" {
		// Windows callbacks take pointer-sized arguments only.
		cb = NewCallback(func(_, _, _, _, _, _, _, _, a8, a9 uintptr) int64 {
			return body(int64(int32(a8)), int64(int32(a9)))
		})
	} else {
		cb = NewCallback(func(_, _, _, _, _, _, _, _, a8, a9 int32) int64 {
			return body(int64(a8), int64(a9))
		})
	}
	requireStructLib(t)
	fn, err := GetSymbol(structTestLib, "cb_call_stack_i32x10")
	if err != nil {
		t.Fatal(err)
	}
	cif := prepareCIF(t, -1, types.SInt64TypeDescriptor, types.PointerTypeDescriptor)
	var result int64
	callBridge(t, cif, fn, unsafe.Pointer(&result), []unsafe.Pointer{unsafe.Pointer(&cb)})
	if !moved {
		t.Fatal("the callback did not move the goroutine stack")
	}
	if result != 910 {
		t.Fatalf("result %v, want 910", result)
	}
}

// grow uses depth frames of about 600 bytes and returns v.
//
//go:noinline
func grow(depth int, v int64) int64 {
	var pad [512]byte
	pad[depth%len(pad)] = byte(depth)
	if depth == 0 {
		return v
	}
	return grow(depth-1, v) + int64(pad[depth%len(pad)]) - int64(byte(depth))
}

//go:build windows && amd64

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestCallFunctionDoesNotAllocateWindows guards the Windows amd64 call path's
// zero-allocation promise: an ordinary call with a prepared avalue must not
// allocate, whatever the number of argument slots. The Windows arm64 path
// builds its argument layout separately (internal/arch/arm64) and is out of
// scope here.
//
// Sleep is a cheap, side-effect-free Win32 function: void Sleep(DWORD). The
// extra argument slots in the five-argument case are ignored by the callee
// (Win64: the first argument is in RCX) and exist only to exercise the slot
// loop the way a real five-argument call does.
func TestCallFunctionDoesNotAllocateWindows(t *testing.T) {
	handle, err := LoadLibrary("kernel32.dll")
	if err != nil {
		t.Fatalf("LoadLibrary(kernel32.dll) failed: %v", err)
	}
	defer FreeLibrary(handle)

	sym, err := GetSymbol(handle, "Sleep")
	if err != nil {
		t.Fatalf("GetSymbol(Sleep) failed: %v", err)
	}

	for _, n := range []int{1, 5} {
		argTypes := make([]*types.TypeDescriptor, n)
		avalue := make([]unsafe.Pointer, n)
		values := make([]uint32, n)
		for i := range argTypes {
			argTypes[i] = types.UInt32TypeDescriptor
			avalue[i] = unsafe.Pointer(&values[i])
		}

		cif := &types.CallInterface{}
		if err := PrepareCallInterface(cif, types.DefaultCall, types.VoidTypeDescriptor, argTypes); err != nil {
			t.Fatalf("%d args: PrepareCallInterface failed: %v", n, err)
		}

		allocs := testing.AllocsPerRun(100, func() {
			if _, err := CallFunction(cif, sym, nil, avalue); err != nil {
				t.Fatalf("%d args: CallFunction failed: %v", n, err)
			}
		})
		if allocs != 0 {
			t.Fatalf("%d args: CallFunction allocated %.1f heap allocations per call, want 0", n, allocs)
		}
	}
}

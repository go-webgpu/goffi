//go:build amd64 && windows

package amd64

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch/argcopy"
	"github.com/go-webgpu/goffi/types"
)

// maxWindowsSlots is the number of argument slots (RCX, RDX, R8, R9 and the
// stack slots) the Windows call path accepts. 42 is goffi's own cap: it was
// syscall.SyscallN's fixed limit on Go 1.25 and 1.26 (runtime maxArgs), and
// Go 1.27 passes the arguments as a slice instead. Win32 has functions with
// 14 parameters (CreateFontW) and more; the fixed array stays on the
// goroutine stack.
const maxWindowsSlots = 42

// Execute implements arch.FunctionCaller for Windows AMD64.
// errnoFn is always 0 on Windows (ErrnoFnAddr returns 0); cerrno is the
// GetLastError value syscall.SyscallN captured after the call.
func (i *Implementation) Execute(
	cif *types.CallInterface,
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
	errnoFn uintptr,
) (cerrno uintptr, err error) {
	// Win64 ABI: arguments are passed in numbered slots.
	// First 4 args: RCX, RDX, R8, R9 (integer) or XMM0-XMM3 (float).
	// Args 5+: on the stack.
	// syscall.SyscallN handles the full Win64 stack layout including shadow space.
	//
	// A struct result that is not 1, 2, 4 or 8 bytes is returned through a
	// hidden pointer to caller memory passed as the first argument, shifting
	// the others by one slot (libffi src/x86/ffiw64.c). rvalue is that memory;
	// ffi.CallFunctionContext supplies a buffer when the caller passes nil.
	sret := cif.Flags&types.ReturnViaPointer != 0
	first := 0
	if sret {
		first = 1
	}
	// PrepareCallInterface allows 4 register slots and 38 stack slots
	// (ffi/cif.go maxStackSlots); a CallInterface filled in by hand skips that
	// check, so it is repeated here.
	if n := first + len(cif.ArgTypes); n > maxWindowsSlots {
		return 0, fmt.Errorf("goffi: %d argument slots exceed the Windows call path limit of %d", n, maxWindowsSlots)
	}
	// The argument slots live in a fixed stack array, as on the Unix path.
	// A dynamic make() of five or more slots fell back to the heap and cost
	// one allocation per call (found by wgpu's Windows benchmarks: CmdDraw
	// 48 B, CmdBindDescriptorSets 64 B); a fixed array stays on the stack.
	var slots [maxWindowsSlots]uintptr
	args := slots[:first+len(cif.ArgTypes)]
	if sret {
		args[0] = uintptr(rvalue)
	}

	// Structs passed by reference get a copy: the callee owns the memory and
	// may write to it, and that must not reach the caller's Go value. The
	// copies are pooled heap memory kept until the call returns (argcopy).
	var copies *argcopy.Copies
	defer func() {
		if copies != nil {
			copies.Put()
		}
	}()

	for idx := range cif.ArgTypes {
		argType := cif.ArgTypes[idx]
		slot := first + idx

		switch argType.Kind {
		case types.PointerType:
			args[slot] = *(*uintptr)(avalue[idx])
		case types.SInt8Type, types.UInt8Type:
			args[slot] = uintptr(*(*uint8)(avalue[idx]))
		case types.SInt16Type, types.UInt16Type:
			args[slot] = uintptr(*(*uint16)(avalue[idx]))
		case types.SInt32Type, types.UInt32Type, types.IntType:
			args[slot] = uintptr(*(*uint32)(avalue[idx]))
		case types.SInt64Type, types.UInt64Type:
			args[slot] = uintptr(*(*uint64)(avalue[idx]))
		case types.FloatType:
			// Use math.Float32bits to preserve the exact 32-bit IEEE-754 pattern
			// in the XMM register slot. Widening to float64 corrupts the bit pattern
			// because callee reads only the lower 32 bits from the XMM register.
			args[slot] = uintptr(math.Float32bits(*(*float32)(avalue[idx])))
		case types.DoubleType:
			// Pass float64 as raw bit pattern
			args[slot] = *(*uintptr)(avalue[idx])
		case types.StructType:
			// Windows x64 ABI: structs of exactly 1, 2, 4, or 8 bytes are passed by
			// value (integer register / stack slot). All other sizes are passed by
			// reference — the caller passes a pointer to a copy of the struct.
			switch argType.Size {
			case 1:
				args[slot] = uintptr(*(*uint8)(avalue[idx]))
			case 2:
				args[slot] = uintptr(*(*uint16)(avalue[idx]))
			case 4:
				args[slot] = uintptr(*(*uint32)(avalue[idx]))
			case 8:
				args[slot] = *(*uintptr)(avalue[idx])
			default:
				// A CallInterface filled in by hand skips the size check in
				// ffi.PrepareCallInterface, and make panics on a huge size.
				if argType.Size > 1<<30 {
					return 0, fmt.Errorf("goffi: a %d-byte argument exceeds the 1 GiB the Windows call path supports",
						argType.Size)
				}
				if copies == nil {
					copies = argcopy.Get()
				}
				args[slot] = copies.Copy(avalue[idx], argType.Size)
			}
		default:
			// For unknown/composite types, treat as pointer to value
			args[slot] = uintptr(avalue[idx])
		}
	}

	// Call via syscall.SyscallN — handles all args including stack args (5+).
	// On windows/amd64, its second result contains the raw XMM0 bits so callers
	// can recover scalar floating-point return values.
	// Its third result is GetLastError() read on the calling thread right after
	// the call; reading it later from Go could see another call's value.
	ret, floatRet, lastErr := syscall.SyscallN(uintptr(fn), args...)

	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)
	runtime.KeepAlive(copies)

	returnBits := ret
	if cif.ReturnType.Kind == types.FloatType || cif.ReturnType.Kind == types.DoubleType {
		returnBits = floatRet
	}

	// On Windows the errno CallFunction returns is the thread's last-error
	// value (GetLastError), the error code Win32 functions set.
	return uintptr(lastErr), i.handleReturn(cif, rvalue, uint64(returnBits), 0, 0, 0)
}

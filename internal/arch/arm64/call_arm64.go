//go:build arm64 && (linux || darwin || windows || freebsd || netbsd)

// AAPCS64 ABI implementation (Linux, macOS, Windows, FreeBSD on ARM64)
// All ARM64 platforms use the same AAPCS64 calling convention for non-variadic
// functions; Apple platforms pack stack arguments differently (see layout.go).
// See: https://learn.microsoft.com/en-us/cpp/build/arm64-windows-abi-conventions

package arm64

import (
	"fmt"
	"math"
	"runtime"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch/argcopy"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

// maxArgBytes bounds the size of one argument, as ffi.PrepareCallInterface
// does. A CallInterface filled in by hand skips that check; without this a
// size near the top of uintptr wraps the stack arithmetic, and a
// by-reference copy makes make panic.
const maxArgBytes = 1 << 30

// smallStackWords is how many stack words a call places without allocating.
const smallStackWords = 16

// StackArgBytes reports how many bytes of stack the arguments of cif need on
// this OS and how many the call path supports. PrepareCallInterface uses it
// to reject calls that do not fit.
func (i *Implementation) StackArgBytes(cif *types.CallInterface) (need, limit uintptr, err error) {
	need, err = stackBytes(cif, runtime.GOOS)
	return need, maxStackBytes, err
}

// Execute performs an AAPCS64 call: arguments are placed as argPlacer says,
// the result is read back by handleReturn.
func (i *Implementation) Execute(
	cif *types.CallInterface,
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
	errnoFn uintptr,
) (cerrno uintptr, err error) {
	// ffi.CallFunctionContext has checked that avalue holds a value for every
	// argument type.
	var (
		gpr    [8]uintptr
		fpr    [8]uint64
		small  [smallStackWords]uintptr
		copies *argcopy.Copies
	)
	defer func() {
		if copies != nil {
			copies.Put()
		}
	}()
	stack := small[:]
	stackMem := unsafe.Slice((*byte)(unsafe.Pointer(&small[0])), len(small)*8)
	gprMem := unsafe.Slice((*byte)(unsafe.Pointer(&gpr[0])), len(gpr)*8)

	// Check every argument's size before laying out any of them: sizing the
	// stack from a later argument whose size is near the top of uintptr would
	// wrap the sum, while values are placed as the arguments are laid out.
	for idx, t := range cif.ArgTypes {
		if t == nil {
			return 0, fmt.Errorf("goffi: argument %d has no type", idx)
		}
		if t.Size > maxArgBytes {
			return 0, fmt.Errorf("goffi: a %d-byte argument exceeds the %d bytes the arm64 call path supports",
				t.Size, uintptr(maxArgBytes))
		}
	}

	placer := newArgPlacer(cif, runtime.GOOS)
	for idx, t := range cif.ArgTypes {
		loc, err := placer.next(idx)
		if err != nil {
			return 0, err
		}
		if placer.stack.Bytes() > uintptr(len(stackMem)) {
			// More stack than small holds: size the area for the whole call
			// once, which also reports a call that needs more than the call
			// path supports, as PrepareCallInterface does.
			need, err := stackBytes(cif, runtime.GOOS)
			if err != nil {
				return 0, err
			}
			if need > maxStackBytes {
				return 0, fmt.Errorf("goffi: arguments need %d bytes of stack, the arm64 call path supports %d",
					need, maxStackBytes)
			}
			grown := make([]uintptr, need/8)
			copy(grown, stack)
			stack = grown
			stackMem = unsafe.Slice((*byte)(unsafe.Pointer(&stack[0])), len(stack)*8)
		}
		val := avalue[idx]

		if loc.byRef {
			// A composite larger than 16 bytes is passed as a pointer to a
			// copy owned by the caller, so the callee may modify it without
			// touching the Go value.
			if copies == nil {
				copies = argcopy.Get()
			}
			ptr := copies.Copy(val, t.Size)
			if loc.kind == locGPR {
				gpr[loc.reg] = ptr
			} else {
				*(*uintptr)(unsafe.Pointer(&stackMem[loc.offset])) = ptr
			}
			continue
		}

		switch loc.kind {
		case locGPR:
			if t.Kind == types.StructType {
				// Raw bytes in consecutive X registers.
				copy(gprMem[loc.reg*8:loc.reg*8+loc.nregs*8], unsafe.Slice((*byte)(val), t.Size))
			} else {
				gpr[loc.reg] = uintptr(loadInteger(t, val))
			}

		case locFPR:
			for k := 0; k < loc.nregs; k++ {
				elem := unsafe.Add(val, uintptr(k)*loc.elem)
				if loc.elem == 4 {
					fpr[loc.reg+k] = uint64(math.Float32bits(*(*float32)(elem)))
				} else {
					fpr[loc.reg+k] = math.Float64bits(*(*float64)(elem))
				}
			}

		case locSplit:
			// A composite from X<reg> through X7, the rest at the bottom of
			// the stack (Windows variadic calls).
			src := unsafe.Slice((*byte)(val), t.Size)
			n := copy(gprMem[loc.reg*8:], src)
			copy(stackMem[loc.offset:], src[n:])

		case locStack:
			dst := stackMem[loc.offset:]
			if loc.widen {
				*(*uint64)(unsafe.Pointer(&dst[0])) = loadInteger(t, val)
			} else {
				copy(dst[:loc.size], unsafe.Slice((*byte)(val), loc.size))
			}
		}
	}

	// Determine if we need to pass X8 for large struct return (sret)
	var r8 uintptr
	if cif.Flags&types.ReturnViaPointer != 0 {
		// For sret, pass rvalue pointer in X8 - callee writes directly to it
		r8 = uintptr(rvalue)
	}

	// Call via our ARM64 syscall wrapper; errnoFn is non-zero on Unix, 0 on Windows.
	// When errnoFn is 0, the assembly skips errno capture (CBZ).
	stackWords := placer.stack.Bytes() / 8
	ret1, ret2, fret, capturedErrno := gosyscall.CallNFloatErrno(uintptr(fn), gpr, fpr, stack[:stackWords], r8, errnoFn)

	runtime.KeepAlive(avalue)
	runtime.KeepAlive(copies)

	// Handle return value based on type
	return capturedErrno, i.handleReturn(cif, rvalue, uint64(ret1), uint64(ret2), fret)
}

// loadInteger reads an integer or pointer argument and sign- or zero-extends
// it to 64 bits. A float or double (in an X register in a Windows variadic
// call) keeps its bits, a float in the low 32.
func loadInteger(t *types.TypeDescriptor, p unsafe.Pointer) uint64 {
	switch t.Kind {
	case types.FloatType:
		return uint64(*(*uint32)(p))
	case types.SInt8Type:
		return uint64(int64(*(*int8)(p)))
	case types.UInt8Type:
		return uint64(*(*uint8)(p))
	case types.SInt16Type:
		return uint64(int64(*(*int16)(p)))
	case types.UInt16Type:
		return uint64(*(*uint16)(p))
	case types.SInt32Type, types.IntType:
		return uint64(int64(*(*int32)(p)))
	case types.UInt32Type:
		return uint64(*(*uint32)(p))
	default: // SInt64Type, UInt64Type, PointerType
		return *(*uint64)(p)
	}
}

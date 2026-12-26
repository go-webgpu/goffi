//go:build amd64 && (linux || darwin || freebsd || netbsd)

// Unix implementation using System V AMD64 ABI (Linux, macOS, FreeBSD, etc.)
// The argument layout is layout_sysv.go; this file places the values.

package amd64

import (
	"fmt"
	"math"
	"runtime"
	"unsafe"

	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

// loadWord returns the n (1-8) bytes at p in the low bytes of a word. It reads
// exactly n bytes: p points into the caller's value, which may end there.
func loadWord(p unsafe.Pointer, n uintptr) uintptr {
	var w uintptr
	copy((*[8]byte)(unsafe.Pointer(&w))[:n], unsafe.Slice((*byte)(p), n))
	return w
}

// smallStackWords is how many stack words a call places without allocating.
const smallStackWords = 16

// smallArgs is how many arguments a call keeps placements for on its stack.
// Above it, a separate sizing pass is followed by placement in the value loop,
// so the fixed array does not truncate calls or grow placement storage. The
// stack-word buffer still allocates above smallStackWords. Zero-size structs
// occupy no register or stack word, so no fixed ABI argument-count limit applies.
const smallArgs = 16

func (i *Implementation) Execute(
	cif *types.CallInterface,
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
	errnoFn uintptr,
) (cerrno uintptr, err error) {
	// The stack area is sized before any value is placed, so an argument list
	// that does not fit is an error, never a write past the area. A
	// CallInterface filled in by hand reaches this point without the check in
	// PrepareCallInterface.
	// An argument larger than the whole stack area cannot fit, and checking
	// it first keeps the sum in sysvStackBytes from wrapping around.
	hasStruct := false
	for _, argType := range cif.ArgTypes {
		if argType.Kind == types.StructType {
			hasStruct = true
		}
		if argType.Size > MaxStackBytes {
			return 0, fmt.Errorf("goffi: a %d-byte argument exceeds the %d bytes of stack the amd64 call path supports",
				argType.Size, MaxStackBytes)
		}
	}
	// A struct result in memory is returned through caller memory whose
	// address is the hidden first argument in RDI; the callee writes the
	// result there directly.
	sret := sysvRetInMemory(cif)
	// Calls with no struct argument size the stack and place values with the
	// scalar fast path only: placeScalar is cheap enough to run in both loops,
	// while the stored placements below cost scalar-only calls more than they
	// save.
	//
	// Calls with a struct classify their arguments with place, which walks
	// struct members. On the common path (at most smallArgs arguments) each
	// argument is classified and placed once: the placements size the stack
	// area and then say where each value goes. Above smallArgs the placements
	// are not kept: the stack area is sized by sysvStackBytes and each
	// argument is placed in the value loop below, so the array never truncates
	// a call and placement storage does not grow.
	var alloc SysVAllocator
	var places []sysvPlacement
	var stackBytes uintptr
	keepPlaces := false
	switch {
	case !hasStruct:
		var sizer SysVAllocator
		if sret {
			sizer.GPR()
		}
		for _, argType := range cif.ArgTypes {
			sizer.placeScalar(argType)
		}
		stackBytes = sizer.StackBytes()
	case len(cif.ArgTypes) <= smallArgs:
		keepPlaces = true
		if sret {
			alloc.GPR()
		}
		// Declared here, not with the other locals, so a call without a
		// struct argument never zeroes the array.
		smallPlaces := [smallArgs]sysvPlacement{}
		places = smallPlaces[:len(cif.ArgTypes)]
		for idx, argType := range cif.ArgTypes {
			places[idx] = alloc.placeArg(argType)
		}
		stackBytes = alloc.StackBytes()
	default:
		stackBytes = sysvStackBytes(cif)
	}
	if stackBytes > MaxStackBytes {
		return 0, fmt.Errorf("goffi: arguments need %d bytes of stack, the amd64 call path supports %d",
			stackBytes, MaxStackBytes)
	}
	var (
		gpr   [sysvGPRs]uintptr
		sse   [sysvSSEs]float64
		small [smallStackWords]uintptr
	)
	var stack []uintptr
	if n := int(stackBytes / 8); n > len(small) {
		stack = make([]uintptr, n)
	} else {
		stack = small[:n]
	}
	setSSE := func(reg uint8, bits uintptr) {
		*(*uintptr)(unsafe.Pointer(&sse[reg])) = bits
	}

	// ffi.CallFunctionContext has checked that avalue holds a value for every
	// argument type.
	if !hasStruct {
		if sret {
			gpr[0] = uintptr(rvalue) // RDI, taken first
		}
		placer := SysVAllocator{}
		if sret {
			placer.GPR()
		}
		for idx, argType := range cif.ArgTypes {
			w := scalarWord(argType, avalue[idx])
			switch reg, sse, word := placer.placeScalar(argType); {
			case reg < 0:
				stack[word] = w
			case sse:
				setSSE(uint8(reg), w)
			default:
				gpr[reg] = w
			}
		}
	} else {
		if sret {
			gpr[0] = uintptr(rvalue) // RDI, taken first
			if !keepPlaces {
				alloc.GPR() // the value loop places arguments into alloc
			}
		}
		for idx, argType := range cif.ArgTypes {
			val := avalue[idx]
			var p sysvPlacement
			if keepPlaces {
				p = places[idx]
			} else {
				p = alloc.placeArg(argType)
			}

			if argType.Kind == types.StructType {
				if p.onStack {
					sz := argType.Size
					for off := uintptr(0); off < sz; off += 8 {
						stack[int(p.word)+int(off/8)] = loadWord(unsafe.Add(val, off), min(8, sz-off))
					}
					continue
				}
				for k := range int(p.n) {
					off := uintptr(k) * 8
					w := loadWord(unsafe.Add(val, off), min(8, argType.Size-off))
					if p.sse[k] {
						setSSE(p.reg[k], w)
					} else {
						gpr[p.reg[k]] = w
					}
				}
				continue
			}

			w := scalarWord(argType, val)
			switch {
			case p.onStack:
				stack[p.word] = w
			case p.sse[0]:
				setSSE(p.reg[0], w)
			default:
				gpr[p.reg[0]] = w
			}
		}
	}

	// Call via syscall; errnoFn is non-zero on Unix, 0 on Windows.
	// When errnoFn is 0, the assembly skips errno capture (TESTQ/JZ).
	ret, r2, fret, fret2, capturedErrno := gosyscall.CallNFloatErrno(uintptr(fn), gpr, sse, stack, errnoFn)

	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)

	// If sret, the callee wrote directly into rvalue — no further copy needed.
	if sret {
		return capturedErrno, nil
	}

	// Handle return value based on type
	retVal := uint64(ret)

	// For float returns, use the float value from XMM0
	if cif.ReturnType.Kind == types.FloatType || cif.ReturnType.Kind == types.DoubleType {
		retVal = *(*uint64)(unsafe.Pointer(&fret))
	}

	return capturedErrno, i.handleReturn(cif, rvalue, retVal, uint64(r2), fret, fret2)
}

// scalarWord returns the register or stack word for a non-struct argument.
// Narrow integers are sign- or zero-extended to the full register, as libffi
// does (src/x86/ffi64.c, ffi_call_int). The psABI leaves the upper bits
// unspecified, but clang-built callees rely on the caller extending char and
// short to 32 bits: Apple clang compiles `int64_t f(int8_t a) { return a; }`
// to `movslq %edi, %rax`. A float keeps its exact 32-bit pattern in the low
// bits: widening it to float64 would corrupt what the callee reads.
func scalarWord(t *types.TypeDescriptor, p unsafe.Pointer) uintptr {
	switch t.Kind {
	case types.FloatType:
		return uintptr(math.Float32bits(*(*float32)(p)))
	case types.DoubleType, types.PointerType, types.SInt64Type, types.UInt64Type:
		return *(*uintptr)(p)
	case types.SInt8Type:
		return uintptr(int64(*(*int8)(p)))
	case types.UInt8Type:
		return uintptr(*(*uint8)(p))
	case types.SInt16Type:
		return uintptr(int64(*(*int16)(p)))
	case types.UInt16Type:
		return uintptr(*(*uint16)(p))
	case types.SInt32Type, types.IntType:
		return uintptr(int64(*(*int32)(p)))
	case types.UInt32Type:
		return uintptr(*(*uint32)(p))
	default:
		// For unknown/composite types, pass as pointer-to-value
		return uintptr(p)
	}
}

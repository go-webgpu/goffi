// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && amd64

package ffi

import (
	"strconv"
	"unsafe"

	archamd64 "github.com/go-webgpu/goffi/internal/arch/amd64"
	"github.com/go-webgpu/goffi/types"
)

// closure is a callback described by a CallInterface (NewClosure).
type closure struct {
	cif types.CallInterface
	fn  ClosureFunc
}

// NewClosure returns a C function pointer whose arguments and result are
// described by cif, a CallInterface prepared with PrepareCallInterface (or
// PrepareCallInterfaceVariadic), and that calls fn. It is the counterpart of
// libffi's ffi_prep_closure_loc, and of NewCallback for signatures Go types
// can't express: structs filled in by hand, such as packed or over-aligned
// ones, or a signature only known at run time.
//
// The descriptors in cif must not change afterwards. Like NewCallback's, the
// function pointer is valid for the rest of the program, and NewClosure and
// NewCallback share their limit of 2000.
//
// NewClosure is implemented on Unix amd64; elsewhere it returns
// ErrClosureUnsupported.
func NewClosure(cif *types.CallInterface, fn ClosureFunc) (uintptr, error) {
	if cif == nil || cif.ReturnType == nil {
		return 0, &InvalidCallInterfaceError{Field: "cif", Reason: "not prepared (use PrepareCallInterface)", Index: -1}
	}
	if fn == nil {
		return 0, &InvalidCallInterfaceError{Field: "fn", Reason: "closure function is nil", Index: -1}
	}
	if cif.Convention != types.UnixCallingConvention {
		return 0, &CallingConventionError{Convention: int(cif.Convention), Platform: "unix/amd64",
			Reason: "closures use the System V convention"}
	}
	for i, t := range cif.ArgTypes {
		if t == nil || t.Kind == types.VoidType {
			return 0, &InvalidCallInterfaceError{Field: "ArgTypes", Reason: "not prepared (use PrepareCallInterface)", Index: i}
		}
	}
	words := closureStackWords(cif)
	if words > callbackMaxStackWords {
		return 0, &InvalidCallInterfaceError{Field: "ArgTypes", Index: -1,
			Reason: "arguments need " + strconv.Itoa(words) + " stack words, at most " +
				strconv.Itoa(callbackMaxStackWords) + " are supported"}
	}

	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()
	if callbacks.count >= maxCallbacks {
		return 0, &InvalidCallInterfaceError{Field: "cif", Reason: "callback limit reached (2000 callbacks maximum)", Index: -1}
	}
	idx := callbacks.count
	callbacks.closures[idx] = &closure{cif: *cif, fn: fn}
	callbacks.stackWords[idx] = words
	callbacks.count++
	return trampolineEntryAddr(idx), nil
}

// closureRetInMemory reports whether the result of cif goes to a buffer of
// the caller's, whose address comes first, in RDI.
func closureRetInMemory(cif *types.CallInterface) bool {
	_, _, memory := archamd64.SysVClasses(cif.ReturnType)
	return cif.ReturnType.Kind == types.StructType && memory
}

// closureStackWords returns how many stack words the arguments of cif take.
func closureStackWords(cif *types.CallInterface) int {
	var alloc archamd64.SysVAllocator
	if closureRetInMemory(cif) {
		alloc.GPR()
	}
	for _, t := range cif.ArgTypes {
		alloc.Place(t)
	}
	return int(alloc.StackBytes() / 8)
}

// alignedBuf returns size zeroed bytes (at least 8) aligned to align.
func alignedBuf(size, align uintptr) unsafe.Pointer {
	size = max(size, 8)
	if align <= 8 {
		return unsafe.Pointer(unsafe.SliceData(make([]uint64, (size+7)/8)))
	}
	b := make([]byte, size+align)
	p := unsafe.Pointer(unsafe.SliceData(b))
	return unsafe.Add(p, (align-uintptr(p)%align)%align)
}

// closureWrap decodes the arguments of a closure from the argument block,
// with the allocator the call path places them with, calls its function and
// puts the result in the return registers (or the caller's buffer).
func closureWrap(a *callbackArgs, c *closure, frame []uintptr) {
	var alloc archamd64.SysVAllocator
	rt := c.cif.ReturnType
	var ret unsafe.Pointer
	if closureRetInMemory(&c.cif) {
		// The function writes the result straight to the caller's buffer.
		sret := frame[callbackSSERegs+alloc.GPR()]
		ret = *(*unsafe.Pointer)(unsafe.Pointer(&sret)) // go.dev/issue/58625
		a.result = sret
	} else {
		ret = alignedBuf(16, 16)
	}

	args := make([]unsafe.Pointer, len(c.cif.ArgTypes))
	for i, t := range c.cif.ArgTypes {
		p := alloc.Place(t)
		buf := alignedBuf(t.Size, t.Alignment)
		dst := unsafe.Slice((*byte)(buf), t.Size)
		if p.OnStack {
			copy(dst, unsafe.Slice((*byte)(unsafe.Pointer(&frame[callbackStackBase+p.Word])), t.Size))
		} else {
			var words [2]uintptr
			for k := range p.N {
				if p.SSE[k] {
					words[k] = frame[p.Reg[k]]
				} else {
					words[k] = frame[callbackSSERegs+p.Reg[k]]
				}
			}
			copy(dst, unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), min(t.Size, 16)))
		}
		args[i] = buf
	}

	c.fn(ret, args)

	if closureRetInMemory(&c.cif) {
		return
	}
	w := *(*uintptr)(ret)
	switch rt.Kind {
	case types.VoidType:
	case types.FloatType, types.DoubleType:
		a.fresult = w
	case types.StructType:
		sse, n, _ := archamd64.SysVClasses(rt)
		setStructResult(a, *(*[2]uintptr)(ret), sse, n)
	default:
		// Integers and pointers. The ABI leaves the bits above a narrow
		// integer unspecified, but clang relies on them being extended, as
		// libffi's closures do.
		a.result = extendInt(w, rt)
	}
}

// extendInt sign- or zero-extends the integer of type t in the low bytes of w.
func extendInt(w uintptr, t *types.TypeDescriptor) uintptr {
	switch t.Kind {
	case types.SInt8Type:
		return uintptr(int64(int8(w)))
	case types.UInt8Type:
		return uintptr(uint8(w))
	case types.SInt16Type:
		return uintptr(int64(int16(w)))
	case types.UInt16Type:
		return uintptr(uint16(w))
	case types.SInt32Type, types.IntType:
		return uintptr(int64(int32(w)))
	case types.UInt32Type:
		return uintptr(uint32(w))
	}
	return w
}

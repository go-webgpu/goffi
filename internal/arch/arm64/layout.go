// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64

package arm64

import (
	"fmt"

	"github.com/go-webgpu/goffi/types"
)

// Argument layout for AAPCS64 and Apple's arm64 variant.
//
// The rules follow the Arm Procedure Call Standard (AAPCS64) parameter
// passing stage C, as implemented by libffi (src/aarch64/ffi.c,
// ffi_call_int and allocate_to_stack), plus the deviations in Apple's
// "Writing ARM64 code for Apple platforms":
//
//   - Integers and pointers use X0-X7, floats and doubles V0-V7. Once a class
//     runs out of registers its arguments go on the stack.
//   - An HFA (one to four floats or doubles, possibly nested) uses consecutive
//     V registers if all of them are free; otherwise no more V registers are
//     used and the whole HFA is copied to the stack.
//   - Any other composite of at most 16 bytes is copied, as raw bytes, into
//     consecutive X registers if enough are free (floating-point members
//     included); otherwise no more X registers are used and it is copied to
//     the stack.
//   - A larger composite is copied to memory owned by the caller and passed
//     as a pointer to the copy.
//   - Standard AAPCS64 aligns every stack argument to at least 8 bytes and
//     widens integers to 64 bits. Apple aligns a stack argument only to its
//     natural alignment and stores exactly its size ("function arguments may
//     consume slots on the stack that are not multiples of 8 bytes"), except
//     variadic arguments, which take whole 8-byte slots. On Apple platforms
//     every variadic argument goes on the stack.

// maxStackBytes is the stack area the call trampoline copies for a C call:
// maxStackArgs 8-byte words.
const maxStackBytes = maxStackArgs * 8

// locKind says where an argument is passed.
type locKind uint8

const (
	locGPR   locKind = iota // X registers reg..reg+nregs-1
	locFPR                  // V registers reg..reg+nregs-1, one element each
	locStack                // stack bytes offset..offset+size-1
)

// argLoc describes where one argument goes.
type argLoc struct {
	kind   locKind
	reg    int     // first register (locGPR, locFPR)
	nregs  int     // registers used (locGPR, locFPR)
	elem   uintptr // locFPR: size of one element, 4 (float) or 8 (double)
	offset uintptr // locStack: offset from the stack pointer at the call
	size   uintptr // bytes of the value (or 8 for a pointer to a copy)
	byRef  bool    // a composite > 16 bytes: a pointer to a copy is passed
	widen  bool    // locStack integer: store sign/zero-extended to 8 bytes
}

// StackAllocator hands out stack offsets for arguments in the order they are
// passed. The ffi package uses it to find callback arguments on the stack.
type StackAllocator struct {
	next     uintptr // next stack offset (NSAA)
	apple    bool
	variadic bool
}

// NewStackAllocator returns an allocator for goos ("darwin" and "ios" use
// Apple's packing, every other OS standard AAPCS64).
func NewStackAllocator(goos string) StackAllocator {
	return StackAllocator{apple: isAppleOS(goos)}
}

// Alloc reserves size bytes for an argument with the given natural alignment
// and returns its offset from the stack pointer at the call.
func (s *StackAllocator) Alloc(align, size uintptr) uintptr {
	if align == 0 {
		align = 1
	}
	if (!s.apple || s.variadic) && align < 8 {
		align = 8
	}
	off := alignOffset(s.next, align)
	s.next = off + size
	return off
}

// Bytes returns the stack space used so far, rounded up to 8 bytes.
func (s *StackAllocator) Bytes() uintptr {
	return alignOffset(s.next, 8)
}

// WidensIntegers reports whether integer stack arguments are stored as
// 8-byte values (standard AAPCS64, Apple variadic) rather than at their own
// size (Apple non-variadic).
func (s *StackAllocator) WidensIntegers() bool {
	return !s.apple || s.variadic
}

func isAppleOS(goos string) bool {
	return goos == "darwin" || goos == "ios"
}

// layoutArgs computes where every argument of cif goes on goos. It depends
// only on the argument types, so PrepareCallInterface can validate a call
// and Execute places the values with the same rules.
func layoutArgs(cif *types.CallInterface, goos string) ([]argLoc, uintptr, error) {
	locs := make([]argLoc, len(cif.ArgTypes))
	p := newArgPlacer(cif, goos)
	for i := range locs {
		loc, err := p.next(i)
		if err != nil {
			return nil, 0, err
		}
		locs[i] = loc
	}
	return locs, p.stack.Bytes(), nil
}

// argPlacer gives the locations of the arguments of cif one at a time, in
// order. Execute places each value as soon as its location is known, so a
// call keeps no layout and allocates none.
type argPlacer struct {
	cif        *types.CallInterface
	stack      StackAllocator
	ngrn, nsrn int // next X / V register
}

func newArgPlacer(cif *types.CallInterface, goos string) argPlacer {
	return argPlacer{cif: cif, stack: NewStackAllocator(goos)}
}

func (p *argPlacer) toStack(align, size uintptr) argLoc {
	return argLoc{kind: locStack, offset: p.stack.Alloc(align, size), size: size}
}

// next returns the location of argument i. It is called for i = 0, 1, ...
// in turn.
func (p *argPlacer) next(i int) (argLoc, error) {
	const nRegs = 8 // X0-X7 and V0-V7

	t := p.cif.ArgTypes[i]
	if t == nil {
		return argLoc{}, fmt.Errorf("goffi: argument %d has no type", i)
	}
	// Apple: from the first variadic argument on, everything goes on the
	// stack in 8-byte slots.
	if p.stack.apple && p.cif.FixedArgCount > 0 && i == p.cif.FixedArgCount {
		p.ngrn, p.nsrn = nRegs, nRegs
		p.stack.variadic = true
	}

	size, align := ensureStructLayout(t)

	switch t.Kind {
	case types.FloatType, types.DoubleType:
		if p.nsrn < nRegs {
			loc := argLoc{kind: locFPR, reg: p.nsrn, nregs: 1, elem: size, size: size}
			p.nsrn++
			return loc, nil
		}
		return p.toStack(align, size), nil

	case types.IntType, types.SInt8Type, types.UInt8Type, types.SInt16Type, types.UInt16Type,
		types.SInt32Type, types.UInt32Type, types.SInt64Type, types.UInt64Type, types.PointerType:
		if p.ngrn < nRegs {
			loc := argLoc{kind: locGPR, reg: p.ngrn, nregs: 1, size: size}
			p.ngrn++
			return loc, nil
		}
		loc := p.toStack(align, size)
		loc.widen = p.stack.WidensIntegers()
		return loc, nil

	case types.StructType:
		if isHFA, count, elemKind := isHomogeneousFloatAggregate(t); isHFA && count <= 4 {
			elem := uintptr(8)
			if elemKind == types.FloatType {
				elem = 4
			}
			if p.nsrn+count <= nRegs {
				loc := argLoc{kind: locFPR, reg: p.nsrn, nregs: count, elem: elem, size: size}
				p.nsrn += count
				return loc, nil
			}
			p.nsrn = nRegs
			return p.toStack(align, size), nil
		}

		if size > 16 {
			// Passed as a pointer to a copy, like a pointer argument.
			if p.ngrn < nRegs {
				loc := argLoc{kind: locGPR, reg: p.ngrn, nregs: 1, size: 8, byRef: true}
				p.ngrn++
				return loc, nil
			}
			loc := p.toStack(8, 8)
			loc.byRef = true
			return loc, nil
		}

		n := int((size + 7) / 8)
		if p.ngrn+n <= nRegs {
			loc := argLoc{kind: locGPR, reg: p.ngrn, nregs: n, size: size}
			p.ngrn += n
			return loc, nil
		}
		p.ngrn = nRegs
		return p.toStack(align, size), nil

	default:
		return argLoc{}, fmt.Errorf("goffi: argument %d: unsupported type kind %d", i, t.Kind)
	}
}

// ArgLocation says where one argument is, for a callback that decodes it.
type ArgLocation struct {
	InGPR, InFPR bool    // in X registers Reg.., or in V registers Reg.., else on the stack
	Reg, NRegs   int     // first register and how many
	Elem         uintptr // InFPR: bytes of one element, 4 or 8 (an HFA takes one V register each)
	Offset       uintptr // on the stack: offset from the stack pointer at the call
	ByRef        bool    // a composite over 16 bytes: the location holds a pointer to a copy
}

// ArgPlacer gives the location of each argument of a CallInterface with the
// rules the call path places them with. The ffi package uses it to decode
// callback arguments.
type ArgPlacer struct{ p argPlacer }

// NewArgPlacer returns a placer for the arguments of cif on goos.
func NewArgPlacer(cif *types.CallInterface, goos string) *ArgPlacer {
	return &ArgPlacer{p: newArgPlacer(cif, goos)}
}

// Next returns the location of argument i; call it for i = 0, 1, ... in turn.
func (a *ArgPlacer) Next(i int) (ArgLocation, error) {
	l, err := a.p.next(i)
	if err != nil {
		return ArgLocation{}, err
	}
	return ArgLocation{InGPR: l.kind == locGPR, InFPR: l.kind == locFPR, Reg: l.reg, NRegs: l.nregs,
		Elem: l.elem, Offset: l.offset, ByRef: l.byRef}, nil
}

// ReturnLayout says how a result of type t comes back (AAPCS64 §6.9): an HFA
// of hfa elements of elem bytes in V0.., a struct over 16 bytes through the
// buffer whose address the caller passes in X8 (inMemory), and anything
// else in X0 and X1, or V0 for a float or double.
func ReturnLayout(t *types.TypeDescriptor) (hfa int, elem uintptr, inMemory bool) {
	if t.Kind != types.StructType {
		return 0, 0, false
	}
	size, _ := ensureStructLayout(t)
	if ok, n, k := isHomogeneousFloatAggregate(t); ok && n <= 4 {
		elem = 8
		if k == types.FloatType {
			elem = 4
		}
		return n, elem, false
	}
	return 0, 0, size > 16
}

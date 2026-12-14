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
//   - A composite's alignment for passing is its "natural alignment", the
//     largest alignment of its members: __attribute__((aligned(16))) on the
//     struct itself does not count (AAPCS64, "Composite Types"; clang's
//     getTypeUnadjustedAlign). A composite of at most 16 bytes whose natural
//     alignment is 16 starts at an even X register and a 16-byte aligned
//     stack slot; any other takes 8-byte stack slots. Windows uses the
//     struct's own alignment instead, aligned(16) included. Apple uses the
//     struct's own alignment for the stack slot, at least 8, and never
//     skips an odd X register. An HFA on the stack is aligned to 8 or 16
//     the same way, on Apple platforms to its element.
//   - A Windows variadic function uses no V registers, for its fixed
//     arguments too. The arguments are laid out in 8-byte slots as if on
//     one stack whose first 64 bytes are X0-X7: floats, doubles and HFAs
//     like integers and other composites. A composite aligned to more than
//     8 bytes starts at a 16-byte boundary, as MSVC's va_arg reads it
//     (clang's __builtin_va_arg does not align it), and a composite may
//     start in X7 and end on the stack.

// maxStackBytes is the stack area the call trampoline copies for a C call:
// maxStackArgs 8-byte words.
const maxStackBytes = maxStackArgs * 8

// nRegs is the number of argument registers of each kind: X0-X7 and V0-V7.
const nRegs = 8

// locKind says where an argument is passed.
type locKind uint8

const (
	locGPR   locKind = iota // X registers reg..reg+nregs-1
	locFPR                  // V registers reg..reg+nregs-1, one element each
	locStack                // stack bytes offset..offset+size-1
	locSplit                // X registers reg..7, then the stack from offset
)

// argLoc describes where one argument goes.
type argLoc struct {
	kind   locKind
	reg    int     // first register (locGPR, locFPR, locSplit)
	nregs  int     // registers used (locGPR, locFPR, locSplit)
	elem   uintptr // locFPR: size of one element, 4 (float) or 8 (double)
	offset uintptr // locStack, locSplit: offset from the stack pointer at the call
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

// Alloc reserves size bytes for an argument with the given alignment and
// returns its offset from the stack pointer at the call.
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
	ngrn, nsrn int  // next X / V register
	windows    bool // aligned(16) counts; variadic functions use no V registers
}

func newArgPlacer(cif *types.CallInterface, goos string) argPlacer {
	return argPlacer{cif: cif, stack: NewStackAllocator(goos), windows: goos == "windows"}
}

func (p *argPlacer) toStack(align, size uintptr) argLoc {
	return argLoc{kind: locStack, offset: p.stack.Alloc(align, size), size: size}
}

// next returns the location of argument i. It is called for i = 0, 1, ...
// in turn.
func (p *argPlacer) next(i int) (argLoc, error) {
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
	if p.windows && p.cif.FixedArgCount > 0 {
		return p.nextWindowsVariadic(i, t, size, align)
	}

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
			if p.stack.apple {
				return p.toStack(elem, size), nil
			}
			return p.toStack(slotAlign(naturalAlign(t)), size), nil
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

		// The alignment that decides an even X register and the stack
		// slot: the natural one, the struct's own on Windows and Apple.
		passAlign := naturalAlign(t)
		if p.windows || p.stack.apple {
			passAlign = align
		}
		if passAlign >= 16 && !p.stack.apple {
			p.ngrn += p.ngrn & 1
		}
		n := int((size + 7) / 8)
		if p.ngrn+n <= nRegs {
			loc := argLoc{kind: locGPR, reg: p.ngrn, nregs: n, size: size}
			p.ngrn += n
			return loc, nil
		}
		p.ngrn = nRegs
		// The composite fills whole 8-byte words of its slot, on Apple
		// platforms too: the next argument starts after them.
		loc := argLoc{kind: locStack, offset: p.stack.Alloc(slotAlign(passAlign), alignOffset(size, 8)), size: size}
		return loc, nil

	default:
		return argLoc{}, fmt.Errorf("goffi: argument %d: unsupported type kind %d", i, t.Kind)
	}
}

// ArgLocation says where one argument is, for a callback that decodes it. An
// argument split between X7 and the stack, which only Windows variadic calls
// have, has no ArgLocation: Next returns an error for it.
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
	if l.kind == locSplit {
		return ArgLocation{}, fmt.Errorf("goffi: argument %d is split between X7 and the stack", i)
	}
	return ArgLocation{InGPR: l.kind == locGPR, InFPR: l.kind == locFPR, Reg: l.reg, NRegs: l.nregs,
		Elem: l.elem, Offset: l.offset, ByRef: l.byRef}, nil
}

// ReturnLayout says how a result of type t comes back (AAPCS64 §6.9): an HFA
// of hfaCount elements of elem bytes in V0.., a struct over 16 bytes through the
// buffer whose address the caller passes in X8 (inMemory), and anything
// else in X0 and X1, or V0 for a float or double.
func ReturnLayout(t *types.TypeDescriptor) (hfaCount int, elem uintptr, inMemory bool) {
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

// nextWindowsVariadic places argument i of a Windows variadic call: in
// 8-byte slots of one area whose first 64 bytes are X0-X7 and the rest the
// stack. A composite larger than 16 bytes is a pointer to a copy; a smaller
// one aligned to more than 8 bytes starts at a 16-byte boundary.
func (p *argPlacer) nextWindowsVariadic(i int, t *types.TypeDescriptor, size, align uintptr) (argLoc, error) {
	const regBytes = nRegs * 8
	var loc argLoc
	switch t.Kind {
	case types.FloatType, types.DoubleType, types.IntType, types.SInt8Type, types.UInt8Type,
		types.SInt16Type, types.UInt16Type, types.SInt32Type, types.UInt32Type,
		types.SInt64Type, types.UInt64Type, types.PointerType:
		loc = argLoc{size: size}
		loc.widen = t.Kind != types.FloatType && t.Kind != types.DoubleType
	case types.StructType:
		loc = argLoc{size: size}
		if size > 16 {
			loc = argLoc{size: 8, byRef: true}
		}
	default:
		return argLoc{}, fmt.Errorf("goffi: argument %d: unsupported type kind %d", i, t.Kind)
	}
	slot := alignOffset(loc.size, 8)
	off := uintptr(p.ngrn) * 8 // the area is contiguous: the stack starts once ngrn is 8
	stackAlign := uintptr(8)
	if t.Kind == types.StructType && !loc.byRef && align > 8 {
		stackAlign = 16
		if off < regBytes {
			off = alignOffset(off, 16)
			p.ngrn = int(off / 8)
		}
	}
	switch {
	case off+slot <= regBytes:
		loc.kind, loc.reg, loc.nregs = locGPR, p.ngrn, int(slot/8)
		loc.widen = false
		p.ngrn += loc.nregs
	case off >= regBytes:
		loc.kind, loc.offset = locStack, p.stack.Alloc(stackAlign, loc.size)
	default:
		// Arguments fill X0-X7 before the stack, so the rest of a split
		// composite starts at [sp].
		loc.kind, loc.reg, loc.nregs = locSplit, p.ngrn, int((regBytes-off)/8)
		loc.offset = p.stack.Alloc(8, slot-(regBytes-off))
		loc.widen = false
		p.ngrn = nRegs
	}
	return loc, nil
}

// naturalAlign is the alignment AAPCS64 passes a composite by: the largest
// alignment of its members, each capped by the struct's own (a packed
// struct's members count as packed), but not raised by an alignment the
// struct itself declares. Arrays described as one wide member count with
// their element's alignment. t has been laid out by ensureStructLayout.
func naturalAlign(t *types.TypeDescriptor) uintptr {
	if t.Kind != types.StructType || len(t.Members) == 0 {
		return max(t.Alignment, 1)
	}
	a := uintptr(1)
	for _, m := range t.Members {
		if m == nil {
			continue
		}
		ma := m.Alignment
		if ma == 0 {
			ma = scalarAlign(m.Kind)
		}
		a = max(a, min(ma, t.Alignment))
	}
	return a
}

// slotAlign is the stack alignment of a composite whose alignment for
// passing is a: 16 for 16 or more, otherwise 8.
func slotAlign(a uintptr) uintptr {
	if a >= 16 {
		return 16
	}
	return 8
}

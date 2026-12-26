//go:build amd64

package amd64

import (
	"math"
	"runtime"

	"github.com/go-webgpu/goffi/types"
)

type classification struct {
	GPRCount int
	SSECount int
}

// classifyReturnAMD64 for x86_64.
// Implements SysV AMD64 ABI §3.2.3 return-value classification.
func classifyReturnAMD64(t *types.TypeDescriptor, abi types.CallingConvention) int {
	switch t.Kind {
	case types.VoidType:
		return types.ReturnVoid
	case types.FloatType:
		return types.ReturnInXMM32
	case types.DoubleType:
		return types.ReturnInXMM64
	case types.StructType:
		if runtime.GOOS != "windows" {
			if t.Size > 8 && t.Size <= 16 {
				// One walk: MEMORY (unaligned member), a trailing padding
				// eightbyte, or the two return registers.
				return classifySysvReturn9to16(t)
			}
			if t.Size <= 16 && sysvHasUnalignedMember(t) {
				// MEMORY class: sret pointer (also for small packed structs).
				return types.ReturnViaPointer | types.ReturnVoid
			}
		}
		// System V: a struct of one eightbyte whose members are all float or
		// double is SSE class and comes back in XMM0 ({float}, {double},
		// {float, float}). Win64 returns 1/2/4/8-byte structs in RAX whatever
		// their members.
		if runtime.GOOS != "windows" && t.Size <= 8 && classifyEightbyte(t, 0, t.Size) {
			return types.ReturnInXMM64
		}
		switch t.Size {
		case 1:
			return types.ReturnSInt8
		case 2:
			return types.ReturnSInt16
		case 4:
			return types.ReturnSInt32
		case 8:
			return types.ReturnInt64
		default:
			if t.Size > 16 || runtime.GOOS == "windows" {
				// MEMORY class (>16B) or Windows (all structs >8B): sret pointer.
				// Win64 ABI: structs not exactly 1/2/4/8 bytes are returned by reference.
				return types.ReturnViaPointer | types.ReturnVoid
			}
			// Odd Unix sizes (3, 5, 6, 7 bytes; 1, 2, 4 and 8 returned above
			// and 9-16 classified in classifySysvReturn9to16): classify each
			// eightbyte; INTEGER wins over SSE within one.
			eb0SSE := classifyEightbyte(t, 0, 8)
			eb1SSE := classifyEightbyte(t, 8, t.Size)
			switch {
			case eb0SSE && eb1SSE:
				return types.ReturnStXmm0Xmm1 // {SSE, SSE}     — XMM0 : XMM1
			case eb0SSE:
				return types.ReturnStXmm0Rax // {SSE, INTEGER} — XMM0 : RAX
			case eb1SSE:
				return types.ReturnStRaxXmm0 // {INTEGER, SSE} — RAX  : XMM0
			default:
				return types.ReturnStRaxRdx // {INTEGER, INTEGER} — RAX : RDX
			}
		}
	default:
		if t.Size <= 8 {
			return types.ReturnInt64
		}
		return types.ReturnViaPointer | types.ReturnVoid
	}
}

// sysvHasUnalignedMember reports whether struct t has a scalar member, at any
// nesting depth, whose offset is not a multiple of the natural alignment of
// its kind, as in a packed struct { char c; int i; }. System V AMD64 ABI §3.2.3: such an object has
// class MEMORY, so it is passed on the stack and returned through a hidden
// pointer whatever its size. ffi's TestPackedStructs_MatchGCCAndClang checks
// 48 layouts against both compilers. They disagree on three, which goffi
// cannot match for both: a nested struct whose own alignment is broken while
// its scalars stay aligned (gcc: registers, clang: memory; goffi follows
// gcc), and an array of packed structs whose later elements are unaligned
// (descriptors have no array kind; goffi follows clang). A descriptor with a
// size but no members cannot be checked and is classified by size alone.
func sysvHasUnalignedMember(t *types.TypeDescriptor) bool {
	s := sysvStruct{limit: t.Size}
	s.walk(t, 0)
	return s.unaligned
}

// sysvClassifySmall classifies a struct of at most 16 bytes in one walk.
// sse reports whether each of the n eightbytes that take a register is SSE
// (false is INTEGER), and memory is the System V MEMORY class (an unaligned
// member). A second eightbyte that only holds padding takes no register and
// is not counted in n (see sysvStruct.eightbytes).
func sysvClassifySmall(t *types.TypeDescriptor) (sse [2]bool, n int, memory bool) {
	s := sysvStruct{limit: t.Size}
	s.walk(t, 0)
	if s.unaligned {
		return sse, 0, true
	}
	n = s.eightbytes(t.Size)
	for i := range n {
		sse[i] = s.field[i] && !s.integer[i]
	}
	return sse, n, false
}

// classifySysvReturn9to16 classifies a 9-16 byte struct result on System V.
// One walk finds MEMORY (an unaligned member), how many eightbytes take a
// register (a second eightbyte of padding takes none), and their classes.
func classifySysvReturn9to16(t *types.TypeDescriptor) int {
	sse, n, memory := sysvClassifySmall(t)
	if memory {
		return types.ReturnViaPointer | types.ReturnVoid
	}
	if n == 1 {
		// The second eightbyte is padding: returned as an 8-byte struct.
		if sse[0] {
			return types.ReturnInXMM64
		}
		return types.ReturnInt64
	}
	switch {
	case sse[0] && sse[1]:
		return types.ReturnStXmm0Xmm1 // {SSE, SSE}     — XMM0 : XMM1
	case sse[0]:
		return types.ReturnStXmm0Rax // {SSE, INTEGER} — XMM0 : RAX
	case sse[1]:
		return types.ReturnStRaxXmm0 // {INTEGER, SSE} — RAX  : XMM0
	default:
		return types.ReturnStRaxRdx // {INTEGER, INTEGER} — RAX : RDX
	}
}

// classifyEightbyte reports whether the eightbyte [startOff, endOff) of struct
// t is SSE class: every scalar member that starts in it, at any nesting depth,
// is a float or double (System V AMD64 ABI §3.2.3: the classes of all fields
// in an eightbyte are merged and INTEGER wins; libffi classify_argument walks
// nested structs the same way). An eightbyte with no member is not SSE.
// startOff is a multiple of 8 and endOff at most startOff+8; only the first
// two eightbytes can be SSE, as a larger struct is MEMORY.
func classifyEightbyte(t *types.TypeDescriptor, startOff, endOff uintptr) bool {
	eb := startOff / 8
	if eb >= 2 {
		return false
	}
	s := sysvStruct{limit: endOff}
	s.walk(t, 0)
	return s.field[eb] && !s.integer[eb]
}

// packAlign returns the alignment that caps the members of struct t, or 0
// for none. A packed struct's own alignment caps its members', as
// #pragma pack(n) and __attribute__((packed)) do: a packed {char; int32_t}
// given as {Size 5, Alignment 1} with the predefined descriptors has the
// int32_t at offset 1. The cap applies only when the members laid out at
// their own alignments do not fit in Size, which is what packing changes.
// A struct whose Alignment is merely set too small, such as
// {int32_t; int64_t} as {Size 16, Alignment 4}, keeps its natural layout.
func packAlign(t *types.TypeDescriptor) uintptr {
	if t.Alignment == 0 || t.Size == 0 {
		return 0
	}
	var end uintptr
	for _, m := range t.Members {
		if m == nil {
			continue
		}
		a := memberAlign(m)
		end = (end+a-1)&^(a-1) + m.Size
	}
	if end <= t.Size {
		return 0
	}
	return t.Alignment
}

// sysvStruct is what one walk over the scalar members of a struct finds:
// whether a member is unaligned, which makes the struct MEMORY class, and for
// each of the first two eightbytes whether a member occupies it and whether
// one of those is not a float or double. The call path walks every struct
// argument on every call, so the walk takes no closures and does no work per
// array element.
type sysvStruct struct {
	limit     uintptr // members that start at or past limit are not counted
	unaligned bool
	field     [2]bool // a member starts in or covers the eightbyte
	integer   [2]bool // a member that is not float or double starts in or covers it
}

// walk visits the non-struct members of struct t, placed at base, nested
// structs included, and reports whether it found any member. Offsets follow
// each member's alignment, or its natural alignment when Alignment is 0,
// capped as packAlign says, as in C. A nested struct with no members is
// opaque: cover records the bytes it takes as INTEGER.
func (s *sysvStruct) walk(t *types.TypeDescriptor, base uintptr) bool {
	// packAlign walks the members once more, so it runs only for a struct
	// whose Alignment is below a member's: never for a natural struct.
	packCap, capKnown := uintptr(0), false
	var offset uintptr
	covered := false
	for _, m := range t.Members {
		if m == nil {
			continue
		}
		a := memberAlign(m)
		if t.Alignment > 0 && t.Alignment < a {
			if !capKnown {
				packCap, capKnown = packAlign(t), true
			}
			if packCap > 0 && packCap < a {
				a = packCap
			}
		}
		offset = (offset + a - 1) &^ (a - 1)
		off := base + offset
		switch k := scalarAlign(m.Kind); {
		case m.Kind == types.StructType:
			if !s.walk(m, off) {
				s.cover(off, m.Size)
			}
			covered = true
		case m.Size > k && m.Size%k == 0:
			s.array(m, off, k)
			covered = true
		default:
			// One scalar, the common case, kept free of calls.
			if off%k != 0 {
				s.unaligned = true
			}
			if eb := off / 8; off < s.limit && eb < 2 {
				s.field[eb] = true
				if m.Kind != types.FloatType && m.Kind != types.DoubleType {
					s.integer[eb] = true
				}
			}
			covered = true
		}
		offset += m.Size
	}
	return covered
}

// cover records that an opaque nested struct of size bytes at off occupies
// its eightbytes. With no member kind to classify, every eightbyte it touches
// is INTEGER: it occupies the eightbyte and is never NO_CLASS padding.
func (s *sysvStruct) cover(off, size uintptr) {
	if off >= s.limit || size == 0 {
		return
	}
	if size > s.limit-off {
		size = s.limit - off
	}
	last := (off + size - 1) / 8
	for eb := off / 8; eb <= last && eb < 2; eb++ {
		s.field[eb] = true
		s.integer[eb] = true
	}
}

// eightbytes returns how many eightbytes of a struct of size bytes (at most
// 16), walked into s, take a register. A second eightbyte that only holds
// padding, as in struct __attribute__((aligned(16))) { double d; }, has
// class NO_CLASS (System V AMD64 ABI §3.2.3) and takes none: gcc and clang
// pass that struct in XMM0 alone and return it there. A struct with a size
// but no members is classified by size alone.
func (s *sysvStruct) eightbytes(size uintptr) int {
	n := int((size + 7) / 8)
	if n == 2 && s.field[0] && !s.field[1] {
		n = 1
	}
	return n
}

// array records the non-struct member m at off whose size is a multiple of
// its kind's, and larger: it stands for an array of it (float v[4] as a
// 16-byte FloatType), each element starting where the previous one ends, and
// a float in the second eightbyte makes that eightbyte SSE. The elements are
// counted by range rather than one by one, so the cost does not depend on
// the member's size, and a descriptor that declares a huge member is
// classified at once.
func (s *sysvStruct) array(m *types.TypeDescriptor, off, k uintptr) {
	// Every element is aligned if the first one is: they are k bytes apart.
	if off%k != 0 {
		s.unaligned = true
	}
	if off >= s.limit {
		return
	}
	last := off + (s.limit-1-off)/k*k // start of the last element before limit
	if m.Size-k < s.limit-off {
		last = off + m.Size - k
	}
	integer := m.Kind != types.FloatType && m.Kind != types.DoubleType
	for eb := off / 8; eb <= last/8 && eb < 2; eb++ {
		s.field[eb] = true
		if integer {
			s.integer[eb] = true
		}
	}
}

// classifyArgumentAMD64 for x86_64
func classifyArgumentAMD64(t *types.TypeDescriptor, abi types.CallingConvention) classification {
	res := classification{}
	switch t.Kind {
	case types.FloatType, types.DoubleType:
		res.SSECount = 1
	case types.StructType:
		switch {
		case t.Size > 16:
			// MEMORY class: passed on the stack. No GP or SSE registers consumed.
			// The caller copies the struct bytes; the callee receives a copy on its stack frame.
		case runtime.GOOS != "windows":
			sse, n, memory := sysvClassifySmall(t)
			if memory {
				// MEMORY class: an unaligned member, passed on the stack.
				break
			}
			for i := range n {
				if sse[i] {
					res.SSECount++
				} else {
					res.GPRCount++
				}
			}
		default:
			// Walk members to classify each eightbyte independently.
			// System V AMD64 ABI §3.2.3 merge rule: INTEGER wins over SSE.
			nEightbytes := int(math.Ceil(float64(t.Size) / 8))
			for eb := 0; eb < nEightbytes; eb++ {
				startOff := uintptr(eb * 8)
				endOff := startOff + 8
				if endOff > t.Size {
					endOff = t.Size
				}
				if classifyEightbyte(t, startOff, endOff) {
					res.SSECount++
				} else {
					res.GPRCount++
				}
			}
		}
	default:
		res.GPRCount = int(math.Ceil(float64(t.Size) / 8))
	}
	return res
}

// naturalAlign is the alignment C gives a value of t's kind, the one a member
// is checked against for MEMORY class. The kind decides, not the size: a
// member of a scalar kind may stand for an array of it (uint8_t data[7] as a
// 7-byte UInt8Type), whose alignment is the element's. A struct takes the
// largest alignment of its members.
func naturalAlign(t *types.TypeDescriptor) uintptr {
	if t.Kind == types.StructType {
		a := uintptr(1)
		for _, m := range t.Members {
			if m != nil {
				a = max(a, memberAlign(m))
			}
		}
		return a
	}
	return scalarAlign(t.Kind)
}

// scalarAligns is the natural alignment of each scalar kind, indexed by kind.
var scalarAligns = [...]uint8{
	types.VoidType:    1,
	types.IntType:     4,
	types.FloatType:   4,
	types.DoubleType:  8,
	types.UInt8Type:   1,
	types.SInt8Type:   1,
	types.UInt16Type:  2,
	types.SInt16Type:  2,
	types.UInt32Type:  4,
	types.SInt32Type:  4,
	types.UInt64Type:  8,
	types.SInt64Type:  8,
	types.StructType:  1,
	types.PointerType: 8,
}

// scalarAlign is the natural alignment of a value of scalar kind k, and 1 for
// a kind it does not know.
func scalarAlign(k types.TypeKind) uintptr {
	if uint(k) < uint(len(scalarAligns)) {
		return uintptr(scalarAligns[k])
	}
	return 1
}

// memberAlign is the alignment sysvStruct.walk and packAlign place member m
// at: its Alignment, or its natural alignment when Alignment is 0 ("not
// given").
func memberAlign(m *types.TypeDescriptor) uintptr {
	if m.Alignment > 0 {
		return m.Alignment
	}
	return naturalAlign(m)
}

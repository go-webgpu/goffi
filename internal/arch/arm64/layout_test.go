// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64

package arm64

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// The expected locations follow libffi's aarch64 ffi_call_int and
// allocate_to_stack, and Apple's "Writing ARM64 code for Apple platforms".
// layoutArgs takes the OS as a parameter, so both variants run on any arm64.

func repeatTD(td *types.TypeDescriptor, n int) []*types.TypeDescriptor {
	out := make([]*types.TypeDescriptor, n)
	for i := range out {
		out[i] = td
	}
	return out
}

func structTD(members ...*types.TypeDescriptor) *types.TypeDescriptor {
	return &types.TypeDescriptor{Kind: types.StructType, Members: members}
}

func mustLayout(t *testing.T, goos string, fixed int, args ...*types.TypeDescriptor) ([]argLoc, uintptr) {
	t.Helper()
	cif := &types.CallInterface{ArgTypes: args, ArgCount: len(args), FixedArgCount: fixed}
	locs, bytes, err := layoutArgs(cif, goos)
	if err != nil {
		t.Fatalf("layoutArgs(%s): %v", goos, err)
	}
	return locs, bytes
}

func wantStack(t *testing.T, loc argLoc, offset, size uintptr, widen bool) {
	t.Helper()
	if loc.kind != locStack || loc.offset != offset || loc.size != size || loc.widen != widen {
		t.Errorf("got %+v, want stack offset %d size %d widen %v", loc, offset, size, widen)
	}
}

func wantReg(t *testing.T, loc argLoc, kind locKind, reg, nregs int) {
	t.Helper()
	if loc.kind != kind || loc.reg != reg || loc.nregs != nregs {
		t.Errorf("got %+v, want kind %d reg %d nregs %d", loc, kind, reg, nregs)
	}
}

func TestLayoutInt32StackArgs(t *testing.T) {
	args := repeatTD(types.SInt32TypeDescriptor, 10)

	locs, bytes := mustLayout(t, "linux", 0, args...)
	for i := 0; i < 8; i++ {
		wantReg(t, locs[i], locGPR, i, 1)
	}
	wantStack(t, locs[8], 0, 4, true)
	wantStack(t, locs[9], 8, 4, true)
	if bytes != 16 {
		t.Errorf("linux stack bytes = %d, want 16", bytes)
	}

	// Apple packs the two int32 into one 8-byte word: [sp] and [sp+4].
	locs, bytes = mustLayout(t, "darwin", 0, args...)
	wantStack(t, locs[8], 0, 4, false)
	wantStack(t, locs[9], 4, 4, false)
	if bytes != 8 {
		t.Errorf("darwin stack bytes = %d, want 8", bytes)
	}
}

func TestLayoutFloatStackArgs(t *testing.T) {
	args := repeatTD(types.FloatTypeDescriptor, 10)

	locs, _ := mustLayout(t, "linux", 0, args...)
	for i := 0; i < 8; i++ {
		wantReg(t, locs[i], locFPR, i, 1)
	}
	wantStack(t, locs[8], 0, 4, false)
	wantStack(t, locs[9], 8, 4, false)

	locs, _ = mustLayout(t, "darwin", 0, args...)
	wantStack(t, locs[8], 0, 4, false)
	wantStack(t, locs[9], 4, 4, false)
}

func TestLayoutNarrowIntegerMix(t *testing.T) {
	args := append(repeatTD(types.SInt64TypeDescriptor, 8),
		types.SInt8TypeDescriptor, types.SInt16TypeDescriptor, types.SInt32TypeDescriptor, types.SInt8TypeDescriptor)

	locs, bytes := mustLayout(t, "linux", 0, args...)
	wantStack(t, locs[8], 0, 1, true)
	wantStack(t, locs[9], 8, 2, true)
	wantStack(t, locs[10], 16, 4, true)
	wantStack(t, locs[11], 24, 1, true)
	if bytes != 32 {
		t.Errorf("linux stack bytes = %d, want 32", bytes)
	}

	// Apple: natural alignment, own size: 0, 2, 4, 8 -> 9 bytes, rounded to 16.
	locs, bytes = mustLayout(t, "darwin", 0, args...)
	wantStack(t, locs[8], 0, 1, false)
	wantStack(t, locs[9], 2, 2, false)
	wantStack(t, locs[10], 4, 4, false)
	wantStack(t, locs[11], 8, 1, false)
	if bytes != 16 {
		t.Errorf("darwin stack bytes = %d, want 16", bytes)
	}
}

func TestLayoutHFAOverflowGoesToStackWhole(t *testing.T) {
	hfa := structTD(types.FloatTypeDescriptor, types.FloatTypeDescriptor)
	args := append(repeatTD(types.FloatTypeDescriptor, 7), hfa, types.FloatTypeDescriptor)

	for _, goos := range []string{"linux", "darwin"} {
		locs, _ := mustLayout(t, goos, 0, args...)
		// One V register is left, the HFA needs two: it goes to the stack as
		// one 8-byte block, and no more V registers are used afterwards.
		wantStack(t, locs[7], 0, 8, false)
		if locs[8].kind != locStack {
			t.Errorf("%s: float after an overflowed HFA = %+v, want stack", goos, locs[8])
		}
	}
}

func TestLayoutHFAInRegisters(t *testing.T) {
	cgRect := structTD(
		structTD(types.DoubleTypeDescriptor, types.DoubleTypeDescriptor),
		structTD(types.DoubleTypeDescriptor, types.DoubleTypeDescriptor),
	)
	locs, _ := mustLayout(t, "darwin", 0, types.PointerTypeDescriptor, cgRect)
	wantReg(t, locs[0], locGPR, 0, 1)
	wantReg(t, locs[1], locFPR, 0, 4)
	if locs[1].elem != 8 {
		t.Errorf("nested double HFA element size = %d, want 8", locs[1].elem)
	}
}

func TestLayoutMixedSmallStructUsesXRegisters(t *testing.T) {
	mixed := structTD(types.SInt64TypeDescriptor, types.DoubleTypeDescriptor)
	locs, _ := mustLayout(t, "linux", 0, mixed, types.DoubleTypeDescriptor)
	wantReg(t, locs[0], locGPR, 0, 2)
	wantReg(t, locs[1], locFPR, 0, 1) // the double member did not use V0
}

func TestLayoutSmallStructOverflowStopsXRegisters(t *testing.T) {
	pair := structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor)
	args := append(repeatTD(types.SInt64TypeDescriptor, 7), pair, types.SInt64TypeDescriptor)

	locs, _ := mustLayout(t, "linux", 0, args...)
	// X7 is free but the struct needs two registers: it is copied to the
	// stack, and the int64 after it goes to the stack too (NGRN = 8).
	wantStack(t, locs[7], 0, 16, false)
	wantStack(t, locs[8], 16, 8, true)
}

func TestLayoutLargeStructByReference(t *testing.T) {
	large := structTD(types.UInt64TypeDescriptor, types.UInt64TypeDescriptor, types.UInt64TypeDescriptor)
	locs, _ := mustLayout(t, "linux", 0, large)
	if locs[0].kind != locGPR || !locs[0].byRef || locs[0].reg != 0 {
		t.Errorf("24-byte struct = %+v, want a pointer in X0", locs[0])
	}

	args := append(repeatTD(types.SInt64TypeDescriptor, 8), large)
	locs, _ = mustLayout(t, "darwin", 0, args...)
	if locs[8].kind != locStack || !locs[8].byRef || locs[8].offset != 0 || locs[8].size != 8 {
		t.Errorf("24-byte struct after 8 int64 = %+v, want a pointer at [sp]", locs[8])
	}
}

func TestLayoutAppleVariadicUsesEightByteSlots(t *testing.T) {
	// printf-like: (const char *fmt, ...) called with an int32 and a double.
	args := []*types.TypeDescriptor{types.PointerTypeDescriptor, types.SInt32TypeDescriptor, types.DoubleTypeDescriptor}

	locs, _ := mustLayout(t, "darwin", 1, args...)
	wantReg(t, locs[0], locGPR, 0, 1)
	wantStack(t, locs[1], 0, 4, true)
	wantStack(t, locs[2], 8, 8, false)

	// Linux passes variadic arguments like any other.
	locs, _ = mustLayout(t, "linux", 1, args...)
	wantReg(t, locs[1], locGPR, 1, 1)
	wantReg(t, locs[2], locFPR, 0, 1)
}

// alignedChar is struct __attribute__((aligned(16))) { char c; }: the
// attribute raises the struct's alignment, not its natural alignment.
func alignedChar() *types.TypeDescriptor {
	return &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
		Members: []*types.TypeDescriptor{types.SInt8TypeDescriptor}}
}

// The expected locations below are where clang 22 (aarch64-linux-gnu,
// aarch64-pc-windows-msvc, arm64-apple-macos) reads the arguments.
func TestLayoutAlignedCompositeInRegisters(t *testing.T) {
	// struct { struct aligned16 a; }: a member aligned to 16 makes the
	// natural alignment 16.
	nested := structTD(alignedChar())
	five := repeatTD(types.SInt64TypeDescriptor, 5)

	for _, tc := range []struct {
		goos     string
		s        *types.TypeDescriptor
		reg      int
		lastInX7 bool
		desc     string
	}{
		{"linux", alignedChar(), 5, true, "aligned(16) struct: natural alignment 1, no even register"},
		{"linux", nested, 6, false, "member aligned to 16: even register"},
		{"windows", alignedChar(), 6, false, "Windows counts the struct's own alignment"},
		{"windows", nested, 6, false, "member aligned to 16"},
		{"darwin", alignedChar(), 5, true, "Apple never skips an odd register"},
		{"darwin", nested, 5, true, "Apple never skips an odd register"},
	} {
		args := append(append([]*types.TypeDescriptor{}, five...), tc.s, types.SInt64TypeDescriptor)
		locs, _ := mustLayout(t, tc.goos, 0, args...)
		t.Run(tc.goos+"/"+tc.desc, func(t *testing.T) {
			wantReg(t, locs[5], locGPR, tc.reg, 2)
			if tc.lastInX7 {
				wantReg(t, locs[6], locGPR, 7, 1)
			} else {
				wantStack(t, locs[6], 0, 8, true)
			}
		})
	}
}

func TestLayoutAlignedCompositeOnStack(t *testing.T) {
	eight := repeatTD(types.SInt64TypeDescriptor, 8)
	for _, tc := range []struct {
		goos           string
		s              *types.TypeDescriptor
		structAt, next uintptr
	}{
		{"linux", alignedChar(), 8, 24},
		{"linux", structTD(alignedChar()), 16, 32},
		{"windows", alignedChar(), 16, 32},
		{"darwin", alignedChar(), 16, 32},
		{"darwin", structTD(alignedChar()), 16, 32},
	} {
		args := append(append([]*types.TypeDescriptor{}, eight...), types.SInt8TypeDescriptor, tc.s, types.SInt64TypeDescriptor)
		locs, _ := mustLayout(t, tc.goos, 0, args...)
		if locs[9].kind != locStack || locs[9].offset != tc.structAt || locs[10].offset != tc.next {
			t.Errorf("%s: struct at %+v, next at %+v; want offsets %d and %d", tc.goos, locs[9], locs[10], tc.structAt, tc.next)
		}
	}
}

func TestLayoutSmallCompositeOnStackTakesWholeWords(t *testing.T) {
	// struct __attribute__((packed)) { short a, b; }, then a uint8 and an
	// int64: Apple too gives the struct a whole 8-byte word.
	packed2 := &types.TypeDescriptor{Kind: types.SInt16Type, Size: 2, Alignment: 1}
	p4 := &types.TypeDescriptor{Kind: types.StructType, Size: 4, Alignment: 1,
		Members: []*types.TypeDescriptor{packed2, packed2}}
	args := append(repeatTD(types.SInt64TypeDescriptor, 8), p4, types.UInt8TypeDescriptor, types.SInt64TypeDescriptor)
	for _, goos := range []string{"linux", "darwin", "windows"} {
		locs, _ := mustLayout(t, goos, 0, args...)
		if locs[8].offset != 0 || locs[8].size != 4 || locs[9].offset != 8 || locs[10].offset != 16 {
			t.Errorf("%s: %+v %+v %+v, want offsets 0, 8, 16", goos, locs[8], locs[9], locs[10])
		}
	}
}

func TestLayoutAlignedHFAOnStack(t *testing.T) {
	// struct __attribute__((aligned(16))) { float f[4]; } after the X and V
	// registers are used up and one byte is on the stack.
	h16 := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
		Members: []*types.TypeDescriptor{{Kind: types.FloatType, Size: 16}}}
	args := append(append(repeatTD(types.SInt64TypeDescriptor, 8), types.SInt8TypeDescriptor),
		append(repeatTD(types.DoubleTypeDescriptor, 8), h16, types.SInt64TypeDescriptor)...)
	for _, tc := range []struct {
		goos      string
		hfa, next uintptr
	}{{"linux", 8, 24}, {"windows", 8, 24}, {"darwin", 4, 24}} {
		locs, _ := mustLayout(t, tc.goos, 0, args...)
		if locs[17].kind != locStack || locs[17].offset != tc.hfa || locs[18].offset != tc.next {
			t.Errorf("%s: HFA at %+v, next at %+v; want offsets %d and %d", tc.goos, locs[17], locs[18], tc.hfa, tc.next)
		}
	}
}

func TestLayoutWindowsVariadicUsesNoVRegisters(t *testing.T) {
	// v(int, double, struct aligned16, int64): x0, x1, x2-x3, x4.
	locs, _ := mustLayout(t, "windows", 1, types.SInt32TypeDescriptor, types.DoubleTypeDescriptor,
		alignedChar(), types.SInt64TypeDescriptor)
	wantReg(t, locs[1], locGPR, 1, 1)
	wantReg(t, locs[2], locGPR, 2, 2)
	wantReg(t, locs[3], locGPR, 4, 1)

	// An HFA is a plain composite: v(int, struct { float x, y; }, double).
	hf2 := structTD(types.FloatTypeDescriptor, types.FloatTypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, types.SInt32TypeDescriptor, hf2, types.DoubleTypeDescriptor)
	wantReg(t, locs[1], locGPR, 1, 1)
	wantReg(t, locs[2], locGPR, 2, 1)

	// The fixed arguments too: vf(float, ...).
	locs, _ = mustLayout(t, "windows", 1, types.FloatTypeDescriptor, types.SInt64TypeDescriptor)
	wantReg(t, locs[0], locGPR, 0, 1)
	wantReg(t, locs[1], locGPR, 1, 1)

	// A struct aligned to 16 starts at an even register: v(int, struct
	// aligned16, int64) in X0, X2-X3 and X4, where clang puts them and
	// MSVC's va_arg reads them. After eight int64 it starts at [sp+16].
	locs, _ = mustLayout(t, "windows", 1, types.SInt32TypeDescriptor, alignedChar(), types.SInt64TypeDescriptor)
	wantReg(t, locs[1], locGPR, 2, 2)
	wantReg(t, locs[2], locGPR, 4, 1)
	args := append(repeatTD(types.SInt64TypeDescriptor, 9), alignedChar(), types.SInt64TypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, args...)
	wantStack(t, locs[9], 16, 16, false)
	wantStack(t, locs[10], 32, 8, true)

	// A composite may start in X7 and end on the stack.
	pair := structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor)
	args = append(repeatTD(types.SInt64TypeDescriptor, 7), pair, types.SInt64TypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, args...)
	if l := locs[7]; l.kind != locSplit || l.reg != 7 || l.nregs != 1 || l.offset != 0 || l.size != 16 {
		t.Errorf("16-byte struct after seven int64 = %+v, want X7 and 8 bytes at [sp]", l)
	}
	wantStack(t, locs[8], 8, 8, true)

	// An aligned struct that would start in X7 skips it and goes on the
	// stack whole: v(int64 x7, struct aligned16, int64).
	args = append(repeatTD(types.SInt64TypeDescriptor, 7), alignedChar(), types.SInt64TypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, args...)
	wantStack(t, locs[7], 0, 16, false)
	wantStack(t, locs[8], 16, 8, true)

	// A struct over 16 bytes is a pointer to a copy, in a register or on
	// the stack, and a double on the stack is stored as it is.
	s24 := structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor, types.SInt64TypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, types.SInt32TypeDescriptor, s24)
	if l := locs[1]; l.kind != locGPR || l.reg != 1 || l.nregs != 1 || !l.byRef {
		t.Errorf("24-byte struct = %+v, want a pointer in X1", l)
	}
	args = append(repeatTD(types.SInt64TypeDescriptor, 8), s24, types.DoubleTypeDescriptor)
	locs, _ = mustLayout(t, "windows", 1, args...)
	if l := locs[8]; l.kind != locStack || l.offset != 0 || l.size != 8 || !l.byRef {
		t.Errorf("24-byte struct after eight int64 = %+v, want a pointer at [sp]", l)
	}
	wantStack(t, locs[9], 8, 8, false)

	// A void argument is an error, not a slot.
	cif := &types.CallInterface{ArgTypes: []*types.TypeDescriptor{types.SInt32TypeDescriptor, types.VoidTypeDescriptor},
		ArgCount: 2, FixedArgCount: 1}
	if _, _, err := layoutArgs(cif, "windows"); err == nil {
		t.Error("void variadic argument: no error")
	}

	// Without "...", Windows uses V registers.
	locs, _ = mustLayout(t, "windows", 0, types.SInt32TypeDescriptor, types.DoubleTypeDescriptor)
	wantReg(t, locs[1], locFPR, 0, 1)
}

func TestNaturalAlign(t *testing.T) {
	packed := &types.TypeDescriptor{Kind: types.StructType, Size: 9, Alignment: 1,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt8TypeDescriptor}}
	unset := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 8,
		Members: []*types.TypeDescriptor{{Kind: types.SInt64Type, Size: 8}}}
	tests := []struct {
		name string
		t    *types.TypeDescriptor
		want uintptr
	}{
		{"aligned(16) {char} ignores its own alignment", alignedChar(), 1},
		{"packed {int64; char} caps its members", packed, 1},
		{"member with no alignment uses its kind's", unset, 8},
		{"non-struct uses its own", types.DoubleTypeDescriptor, 8},
		{"empty struct", &types.TypeDescriptor{Kind: types.StructType}, 1},
	}
	for _, tt := range tests {
		if got := naturalAlign(tt.t); got != tt.want {
			t.Errorf("%s: naturalAlign = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestLayoutStackOverflowIsReported(t *testing.T) {
	// Sixteen doubles: eight in V registers, eight 8-byte words on the stack,
	// one more than the call path copies.
	cif := &types.CallInterface{ArgTypes: repeatTD(types.DoubleTypeDescriptor, 16), ArgCount: 16}
	need, limit, err := (&Implementation{}).StackArgBytes(cif)
	if err != nil {
		t.Fatal(err)
	}
	if need != 64 || limit != 56 {
		t.Errorf("StackArgBytes = (%d, %d), want (64, 56)", need, limit)
	}
}

// A CallInterface built by hand has not been checked by PrepareCallInterface,
// so Execute has to reject arguments that do not fit before it places them.
func TestExecuteStackOverflowIsAnError(t *testing.T) {
	cif := &types.CallInterface{
		ArgTypes:   repeatTD(types.DoubleTypeDescriptor, 16),
		ArgCount:   16,
		ReturnType: types.VoidTypeDescriptor,
	}
	vals := make([]float64, 16)
	avalue := make([]unsafe.Pointer, len(vals))
	for i := range vals {
		avalue[i] = unsafe.Pointer(&vals[i])
	}
	// captureABI would store through X0, which is 0 here: reaching it faults.
	fn := unsafe.Pointer(reflect.ValueOf(captureABI).Pointer())
	_, err := (&Implementation{}).Execute(cif, fn, nil, avalue, 0)
	if err == nil || !strings.Contains(err.Error(), "need 64 bytes of stack") {
		t.Errorf("Execute with 64 bytes of stack arguments: err = %v, want the 64-byte stack error", err)
	}
}

func TestReturnLayout(t *testing.T) {
	d := types.DoubleTypeDescriptor
	tests := []struct {
		name     string
		t        *types.TypeDescriptor
		hfaCount int
		elem     uintptr
		inMemory bool
	}{
		{"int64", types.SInt64TypeDescriptor, 0, 0, false},
		{"three floats", structTD(types.FloatTypeDescriptor, types.FloatTypeDescriptor, types.FloatTypeDescriptor), 3, 4, false},
		{"four doubles", structTD(d, d, d, d), 4, 8, false},
		{"{int64, int64}", structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor), 0, 0, false},
		{"24 bytes", structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor, types.SInt64TypeDescriptor), 0, 0, true},
		{"five doubles", structTD(d, d, d, d, d), 0, 0, true},
	}
	for _, tt := range tests {
		n, elem, inMemory := ReturnLayout(tt.t)
		if n != tt.hfaCount || elem != tt.elem || inMemory != tt.inMemory {
			t.Errorf("%s: ReturnLayout = (%d, %d, %v), want (%d, %d, %v)",
				tt.name, n, elem, inMemory, tt.hfaCount, tt.elem, tt.inMemory)
		}
	}
}

// ArgPlacer gives callbacks the locations the call path uses.
func TestArgPlacerMatchesLayout(t *testing.T) {
	hfa3 := structTD(types.FloatTypeDescriptor, types.FloatTypeDescriptor, types.FloatTypeDescriptor)
	s24 := structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor, types.SInt64TypeDescriptor)
	args := append([]*types.TypeDescriptor{types.SInt64TypeDescriptor, hfa3, s24},
		repeatTD(types.DoubleTypeDescriptor, 8)...)
	for _, goos := range []string{"linux", "darwin"} {
		cif := &types.CallInterface{ArgTypes: args, ArgCount: len(args)}
		locs, _, err := layoutArgs(cif, goos)
		if err != nil {
			t.Fatal(err)
		}
		p := NewArgPlacer(cif, goos)
		var sawFPR, sawStack, sawByRef bool
		for i, want := range locs {
			got, err := p.Next(i)
			if err != nil {
				t.Fatalf("%s: Next(%d): %v", goos, i, err)
			}
			if got.InGPR != (want.kind == locGPR) || got.InFPR != (want.kind == locFPR) ||
				got.Reg != want.reg || got.NRegs != want.nregs || got.Elem != want.elem ||
				got.Offset != want.offset || got.ByRef != want.byRef {
				t.Errorf("%s: argument %d: Next = %+v, layoutArgs = %+v", goos, i, got, want)
			}
			sawFPR = sawFPR || (got.InFPR && got.Elem == 4)
			sawStack = sawStack || (!got.InGPR && !got.InFPR)
			sawByRef = sawByRef || got.ByRef
		}
		if !sawFPR || !sawStack || !sawByRef {
			t.Errorf("%s: the signature no longer covers an HFA, a stack argument and a pointer to a copy", goos)
		}
	}

	// A Windows variadic argument split between X7 and the stack has no
	// ArgLocation.
	pair := structTD(types.SInt64TypeDescriptor, types.SInt64TypeDescriptor)
	split := append(repeatTD(types.SInt64TypeDescriptor, 7), pair)
	p := NewArgPlacer(&types.CallInterface{ArgTypes: split, ArgCount: len(split), FixedArgCount: 1}, "windows")
	for i := range split {
		_, err := p.Next(i)
		if (err != nil) != (i == 7) {
			t.Errorf("windows variadic: Next(%d) error = %v", i, err)
		}
	}
}

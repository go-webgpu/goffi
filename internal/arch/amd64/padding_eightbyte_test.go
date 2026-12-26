// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && !windows

package amd64

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// A struct of 9-16 bytes whose second eightbyte is only padding, as
// struct __attribute__((aligned(16))) { double d; } is, takes one register:
// the padding eightbyte has class NO_CLASS. Counting it as INTEGER moved
// every later argument one register along.
func TestSysV_PaddingEightbyteTakesNoRegister(t *testing.T) {
	aligned16 := func(m *types.TypeDescriptor) *types.TypeDescriptor {
		return &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{m}}
	}
	tests := []struct {
		name string
		td   *types.TypeDescriptor
		sse  bool
		ret  int
	}{
		{"aligned(16) {double}", aligned16(types.DoubleTypeDescriptor), true, types.ReturnInXMM64},
		{"aligned(16) {uint16_t}", aligned16(types.UInt16TypeDescriptor), false, types.ReturnInt64},
		{"aligned(16) {float v[2]}", aligned16(&types.TypeDescriptor{Kind: types.FloatType, Size: 8}), true, types.ReturnInXMM64},
	}
	for _, tt := range tests {
		sse, n, memory := sysvClasses(tt.td)
		if memory || n != 1 || sse[0] != tt.sse {
			t.Errorf("%s: sysvClasses = n %d sse %v memory %v, want n 1 sse %v", tt.name, n, sse[0], memory, tt.sse)
		}
		c := classifyArgumentAMD64(tt.td, types.DefaultCall)
		if c.GPRCount+c.SSECount != 1 {
			t.Errorf("%s: classifyArgumentAMD64 = %+v, want one register", tt.name, c)
		}
		if got := classifyReturnAMD64(tt.td, types.DefaultCall); got != tt.ret {
			t.Errorf("%s: classifyReturnAMD64 = %d, want %d", tt.name, got, tt.ret)
		}
		// The next argument takes the register after the struct's one.
		var a SysVAllocator
		a.place(tt.td)
		if p := a.place(types.SInt64TypeDescriptor); p.onStack || (tt.sse && p.reg[0] != 0) || (!tt.sse && p.reg[0] != 1) {
			t.Errorf("%s: the next int64 goes to %+v", tt.name, p)
		}
	}

	// A struct given by size alone keeps both eightbytes.
	opaque := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8}
	if _, n, _ := sysvClasses(opaque); n != 2 {
		t.Errorf("opaque 16-byte struct: %d eightbytes, want 2", n)
	}
}

// Negative controls for the one-eightbyte rule: only a struct whose first
// eightbyte has a member and whose second is padding takes one register.
func TestSysV_PaddingEightbyteNegativeControls(t *testing.T) {
	t.Run("occupied second eightbyte stays two", func(t *testing.T) {
		pairs := []struct {
			name string
			td   *types.TypeDescriptor
			sse  bool
			ret  int
		}{
			{"{int64,int64}", &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
				Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}},
				false, types.ReturnStRaxRdx},
			{"{double,double}", &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
				Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor, types.DoubleTypeDescriptor}},
				true, types.ReturnStXmm0Xmm1},
		}
		for _, tt := range pairs {
			sse, n, memory := sysvClasses(tt.td)
			if memory || n != 2 || sse[0] != tt.sse || sse[1] != tt.sse {
				t.Errorf("%s: sysvClasses = n %d sse %v memory %v, want n 2 sse %v %v", tt.name, n, sse, memory, tt.sse, tt.sse)
			}
			c := classifyArgumentAMD64(tt.td, types.DefaultCall)
			if tt.sse && (c.GPRCount != 0 || c.SSECount != 2) || !tt.sse && (c.GPRCount != 2 || c.SSECount != 0) {
				t.Errorf("%s: classifyArgumentAMD64 = %+v", tt.name, c)
			}
			if got := classifyReturnAMD64(tt.td, types.DefaultCall); got != tt.ret {
				t.Errorf("%s: classifyReturnAMD64 = %d, want %d", tt.name, got, tt.ret)
			}
			var a SysVAllocator
			a.place(tt.td)
			pInt := a.place(types.SInt64TypeDescriptor)
			pDouble := a.place(types.DoubleTypeDescriptor)
			if tt.sse {
				if pInt.onStack || pInt.reg[0] != 0 || pDouble.onStack || pDouble.reg[0] != 2 {
					t.Errorf("%s: following args = int %+v double %+v, want GPR0 and XMM2", tt.name, pInt, pDouble)
				}
			} else if pInt.onStack || pInt.reg[0] != 2 || pDouble.onStack || pDouble.reg[0] != 0 {
				t.Errorf("%s: following args = int %+v double %+v, want GPR2 and XMM0", tt.name, pInt, pDouble)
			}
		}
	})

	t.Run("array spanning both eightbytes stays two SSE", func(t *testing.T) {
		f4 := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{{Kind: types.FloatType, Size: 16, Alignment: 4}}}
		sse, n, memory := sysvClasses(f4)
		if memory || n != 2 || !sse[0] || !sse[1] {
			t.Errorf("aligned(16) float[4]: sysvClasses = n %d sse %v memory %v, want n 2 sse true true", n, sse, memory)
		}
		if c := classifyArgumentAMD64(f4, types.DefaultCall); c.GPRCount != 0 || c.SSECount != 2 {
			t.Errorf("aligned(16) float[4]: classifyArgumentAMD64 = %+v, want two SSE", c)
		}
		if got := classifyReturnAMD64(f4, types.DefaultCall); got != types.ReturnStXmm0Xmm1 {
			t.Errorf("aligned(16) float[4]: classifyReturnAMD64 = %d, want ReturnStXmm0Xmm1", got)
		}
	})

	t.Run("packed and aligned with unaligned member stays MEMORY", func(t *testing.T) {
		packed := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{types.SInt8TypeDescriptor,
				{Kind: types.SInt32Type, Size: 4, Alignment: 1}}}
		if sse, n, memory := sysvClasses(packed); !memory || n != 0 {
			t.Errorf("packed aligned: sysvClasses = n %d sse %v memory %v, want MEMORY", n, sse, memory)
		}
		if c := classifyArgumentAMD64(packed, types.DefaultCall); c.GPRCount != 0 || c.SSECount != 0 {
			t.Errorf("packed aligned: classifyArgumentAMD64 = %+v, want no registers", c)
		}
		if got := classifyReturnAMD64(packed, types.DefaultCall); got != types.ReturnViaPointer|types.ReturnVoid {
			t.Errorf("packed aligned: classifyReturnAMD64 = %d, want sret", got)
		}
		if !sysvRetInMemory(&types.CallInterface{ReturnType: packed, Flags: types.ReturnViaPointer}) {
			t.Error("packed aligned with ReturnViaPointer: sysvRetInMemory = false, want true")
		}
	})

	t.Run("prepared one-eightbyte flags are not sret", func(t *testing.T) {
		aligned16 := func(m *types.TypeDescriptor) *types.TypeDescriptor {
			return &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
				Members: []*types.TypeDescriptor{m}}
		}
		padD := aligned16(types.DoubleTypeDescriptor)
		padU16 := aligned16(types.UInt16TypeDescriptor)
		for _, tt := range []struct {
			name string
			td   *types.TypeDescriptor
			flag int
		}{
			{"aligned(16) {double}", padD, types.ReturnInXMM64},
			{"aligned(16) {uint16_t}", padU16, types.ReturnInt64},
		} {
			if sysvRetInMemory(&types.CallInterface{ReturnType: tt.td, Flags: tt.flag}) {
				t.Errorf("%s with Flags %d: sysvRetInMemory = true, want false", tt.name, tt.flag)
			}
			if sysvRetInMemory(&types.CallInterface{ReturnType: tt.td}) {
				t.Errorf("%s with Flags 0: sysvRetInMemory = true, want false from the member walk", tt.name)
			}
		}
		// The zero-flags fallback still finds MEMORY for an unaligned member.
		packed := &types.TypeDescriptor{Size: 5, Alignment: 1, Kind: types.StructType,
			Members: []*types.TypeDescriptor{types.UInt8TypeDescriptor, types.SInt32TypeDescriptor}}
		if !sysvRetInMemory(&types.CallInterface{ReturnType: packed}) {
			t.Error("packed struct with Flags 0: sysvRetInMemory = false, want true from the member walk")
		}
	})

	t.Run("first eightbyte empty keeps two", func(t *testing.T) {
		empty8 := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 8}
		td := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 8,
			Members: []*types.TypeDescriptor{empty8, types.DoubleTypeDescriptor}}
		sse, n, memory := sysvClasses(td)
		if memory || n != 2 || sse[0] || !sse[1] {
			t.Errorf("empty first eightbyte: sysvClasses = n %d sse %v memory %v, want n 2 sse false true", n, sse, memory)
		}
		if c := classifyArgumentAMD64(td, types.DefaultCall); c.GPRCount != 1 || c.SSECount != 1 {
			t.Errorf("empty first eightbyte: classifyArgumentAMD64 = %+v, want one GP and one SSE", c)
		}
		if got := classifyReturnAMD64(td, types.DefaultCall); got != types.ReturnStRaxXmm0 {
			t.Errorf("empty first eightbyte: classifyReturnAMD64 = %d, want ReturnStRaxXmm0", got)
		}
	})

	t.Run("nested memberless second eightbyte stays two", func(t *testing.T) {
		// {double; nested struct {8 bytes, no members}}: the opaque 8-byte
		// member occupies the second eightbyte (INTEGER), it is not padding.
		opaque8 := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 8}
		td := &types.TypeDescriptor{Kind: types.StructType, Size: 16, Alignment: 16,
			Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor, opaque8}}
		sse, n, memory := sysvClasses(td)
		if memory || n != 2 || !sse[0] || sse[1] {
			t.Errorf("nested opaque second eightbyte: sysvClasses = n %d sse %v memory %v, want n 2 sse true false", n, sse, memory)
		}
		if c := classifyArgumentAMD64(td, types.DefaultCall); c.GPRCount != 1 || c.SSECount != 1 {
			t.Errorf("nested opaque second eightbyte: classifyArgumentAMD64 = %+v, want one GP and one SSE", c)
		}
		if got := classifyReturnAMD64(td, types.DefaultCall); got != types.ReturnStXmm0Rax {
			t.Errorf("nested opaque second eightbyte: classifyReturnAMD64 = %d, want ReturnStXmm0Rax", got)
		}
		var a SysVAllocator
		a.place(td)
		pInt := a.place(types.SInt64TypeDescriptor)
		pDouble := a.place(types.DoubleTypeDescriptor)
		if pInt.onStack || pInt.reg[0] != 1 || pDouble.onStack || pDouble.reg[0] != 1 {
			t.Errorf("nested opaque second eightbyte: following args = int %+v double %+v, want GPR1 and XMM1", pInt, pDouble)
		}
	})
}

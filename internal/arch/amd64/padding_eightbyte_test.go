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

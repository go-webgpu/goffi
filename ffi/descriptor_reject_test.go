// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// Descriptors that cannot describe a C argument are rejected with an error.
// A nil argument used to panic, and a struct that contains itself
// overflowed the stack, which no recover catches.
func TestPrepare_RejectsMalformedDescriptors(t *testing.T) {
	st := func(size, align uintptr, m ...*types.TypeDescriptor) *types.TypeDescriptor {
		return &types.TypeDescriptor{Kind: types.StructType, Size: size, Alignment: align, Members: m}
	}
	self := func(size uintptr) *types.TypeDescriptor {
		s := st(size, 8, types.SInt32TypeDescriptor)
		s.Members = append(s.Members, s)
		return s
	}
	deep := st(0, 0, types.SInt32TypeDescriptor)
	for range maxStructDepth + 1 {
		deep = st(0, 0, deep)
	}
	tests := []struct {
		name string
		arg  *types.TypeDescriptor
	}{
		{"nil argument", nil},
		{"void argument", types.VoidTypeDescriptor},
		{"struct that contains itself", self(0)},
		{"hand-filled struct that contains itself", self(16)},
		{"structs nested too deep", deep},
		{"int32 of 3 bytes", &types.TypeDescriptor{Kind: types.SInt32Type, Size: 3}},
		{"pointer of 4 bytes", &types.TypeDescriptor{Kind: types.PointerType, Size: 4}},
		{"double of 4 bytes", &types.TypeDescriptor{Kind: types.DoubleType, Size: 4}},
		{"struct member of 3 bytes", st(0, 0, &types.TypeDescriptor{Kind: types.SInt32Type, Size: 3})},
	}
	for _, tt := range tests {
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
			[]*types.TypeDescriptor{tt.arg}); err == nil {
			t.Errorf("%s: accepted", tt.name)
		}
	}
}

// A scalar descriptor without a size takes its kind's size, as a struct
// without one is laid out. In a struct it used to take no room, so every
// member after it was misplaced.
func TestPrepare_ScalarWithoutSizeGetsKindSize(t *testing.T) {
	i32 := &types.TypeDescriptor{Kind: types.SInt32Type}
	s := &types.TypeDescriptor{Kind: types.StructType,
		Members: []*types.TypeDescriptor{i32, types.SInt64TypeDescriptor}}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{s}); err != nil {
		t.Fatal(err)
	}
	if i32.Size != 4 || s.Size != 16 || s.Alignment != 8 {
		t.Errorf("int32 member size %d, struct size %d alignment %d; want 4, 16, 8", i32.Size, s.Size, s.Alignment)
	}
	arg := &types.TypeDescriptor{Kind: types.DoubleType}
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{arg}); err != nil || arg.Size != 8 {
		t.Errorf("double argument without size: err %v, size %d", err, arg.Size)
	}
}

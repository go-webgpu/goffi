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

// void is a result type only: a void struct member is no C type, and a void
// result of size 0 is rejected, as libffi does (its err_bad_typedef test).
// The size of a void result is otherwise not used.
func TestPrepare_VoidOnlyAsResult(t *testing.T) {
	voidStruct := &types.TypeDescriptor{Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.SInt32TypeDescriptor, types.VoidTypeDescriptor}}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{voidStruct}); err == nil {
		t.Error("struct with a void member: accepted")
	}
	if err := PrepareCallInterface(&cif, types.DefaultCall, voidStruct, nil); err == nil {
		t.Error("result struct with a void member: accepted")
	}
	// A struct filled in by hand, and a void member one struct down.
	handFilled := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 4,
		Members: []*types.TypeDescriptor{types.SInt32TypeDescriptor, types.VoidTypeDescriptor}}
	nested := &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{
		types.SInt32TypeDescriptor,
		{Kind: types.StructType, Members: []*types.TypeDescriptor{types.VoidTypeDescriptor}}}}
	for name, st := range map[string]*types.TypeDescriptor{"hand-filled": handFilled, "nested": nested} {
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
			[]*types.TypeDescriptor{st}); err == nil {
			t.Errorf("%s struct with a void member: accepted", name)
		}
	}
	if err := PrepareCallInterface(&cif, types.DefaultCall,
		&types.TypeDescriptor{Kind: types.VoidType}, nil); err == nil {
		t.Error("void result of size 0: accepted")
	}
	for _, size := range []uintptr{1, 8} {
		if err := PrepareCallInterface(&cif, types.DefaultCall,
			&types.TypeDescriptor{Kind: types.VoidType, Size: size, Alignment: 1}, nil); err != nil {
			t.Errorf("void result of size %d: %v", size, err)
		}
	}
}

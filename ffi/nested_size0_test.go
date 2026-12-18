// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// A struct left for goffi to lay out (Size 0) inside a struct filled in by
// hand is laid out too. Only structs goffi laid out itself were walked, so
// a packed struct holding a natural one was rejected as smaller than its
// members.
func TestPrepare_Size0StructInsideHandFilled(t *testing.T) {
	inner := func() *types.TypeDescriptor { // struct { uint8_t a; uint16_t b; }
		return &types.TypeDescriptor{Kind: types.StructType,
			Members: []*types.TypeDescriptor{types.UInt8TypeDescriptor, types.UInt16TypeDescriptor}}
	}
	// struct __attribute__((packed)) { struct inner in; float f; }
	in := inner()
	packed := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 1,
		Members: []*types.TypeDescriptor{in, types.FloatTypeDescriptor}}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{packed}); err != nil {
		t.Fatalf("argument: %v", err)
	}
	if in.Size != 4 || in.Alignment != 2 {
		t.Errorf("inner struct: size %d alignment %d, want 4 and 2", in.Size, in.Alignment)
	}
	if packed.Size != 8 || packed.Alignment != 1 {
		t.Errorf("packed struct changed: size %d alignment %d", packed.Size, packed.Alignment)
	}

	// As a result, and two levels down.
	deep := inner()
	ret := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 1,
		Members: []*types.TypeDescriptor{{Kind: types.StructType, Size: 4, Alignment: 1,
			Members: []*types.TypeDescriptor{deep}}, types.FloatTypeDescriptor}}
	if err := PrepareCallInterface(&cif, types.DefaultCall, ret, nil); err != nil {
		t.Fatalf("result: %v", err)
	}
	if deep.Size != 4 {
		t.Errorf("nested inner struct: size %d, want 4", deep.Size)
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (amd64 || arm64) && (linux || darwin || freebsd || windows)

package ffi

import (
	"errors"
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// PrepareCallInterface rejects hand-made descriptors whose size or alignment
// cannot describe a C type, instead of feeding them to the layout code
// (where a non-power-of-two alignment or a wrapping size went wrong).
func TestPrepareCallInterface_RejectsBadLayouts(t *testing.T) {
	u32 := types.UInt32TypeDescriptor
	bad := map[string]*types.TypeDescriptor{
		"scalar with alignment 0": {Kind: types.SInt32Type, Size: 4, Alignment: 0},
		"alignment 3":             {Kind: types.StructType, Size: 9, Alignment: 3, Members: []*types.TypeDescriptor{u32, u32}},
		"struct smaller than its members": {Kind: types.StructType, Size: 4, Alignment: 4,
			Members: []*types.TypeDescriptor{u32, u32}},
		"huge size": {Kind: types.StructType, Size: ^uintptr(0) - 55, Alignment: 8,
			Members: []*types.TypeDescriptor{types.UInt64TypeDescriptor}},
		"member with bad alignment": {Kind: types.StructType, Size: 8, Alignment: 4,
			Members: []*types.TypeDescriptor{u32, {Kind: types.UInt32Type, Size: 4, Alignment: 6}}},
	}
	for name, td := range bad {
		var cif types.CallInterface
		err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, []*types.TypeDescriptor{td})
		var tv *TypeValidationError
		if !errors.As(err, &tv) {
			t.Errorf("%s: err = %v, want *TypeValidationError", name, err)
		}
		var rcif types.CallInterface
		if err := PrepareCallInterface(&rcif, types.DefaultCall, td, nil); !errors.As(err, &tv) {
			t.Errorf("%s as result: err = %v, want *TypeValidationError", name, err)
		}
	}

	ok := map[string]*types.TypeDescriptor{
		"packed {u8, i32}": {Kind: types.StructType, Size: 5, Alignment: 1, Members: []*types.TypeDescriptor{
			types.UInt8TypeDescriptor, {Kind: types.SInt32Type, Size: 4, Alignment: 1}}},
		"opaque 16-byte blob":   {Kind: types.StructType, Size: 16, Alignment: 8},
		"computed from members": {Kind: types.StructType, Members: []*types.TypeDescriptor{u32, types.DoubleTypeDescriptor}},
	}
	for name, td := range ok {
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, []*types.TypeDescriptor{td}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

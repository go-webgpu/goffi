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
		"alignment 3": {Kind: types.StructType, Size: 9, Alignment: 3, Members: []*types.TypeDescriptor{u32, u32}},
		"struct smaller than its members": {Kind: types.StructType, Size: 4, Alignment: 4,
			Members: []*types.TypeDescriptor{u32, u32}},
		// Within 7 of the top of uintptr: the stack-size sum wrapped to 0 and
		// CallFunction panicked with index out of range.
		"huge size": {Kind: types.StructType, Size: ^uintptr(0) - 6, Alignment: 8,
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
		// The README's form: Size and Alignment on the struct, predefined
		// member descriptors. The struct's alignment caps its members'.
		"packed {u8, i32}, README form": {Kind: types.StructType, Size: 5, Alignment: 1, Members: []*types.TypeDescriptor{
			types.UInt8TypeDescriptor, types.SInt32TypeDescriptor}},
		"pack(2) {u8, i32}": {Kind: types.StructType, Size: 6, Alignment: 2, Members: []*types.TypeDescriptor{
			types.UInt8TypeDescriptor, types.SInt32TypeDescriptor}},
		"opaque 16-byte blob":   {Kind: types.StructType, Size: 16, Alignment: 8},
		"computed from members": {Kind: types.StructType, Members: []*types.TypeDescriptor{u32, types.DoubleTypeDescriptor}},
		// Alignment 0 means "not given"; existing callers fill descriptors so.
		"scalar with alignment 0":   {Kind: types.SInt32Type, Size: 4},
		"16-byte blob, alignment 0": {Kind: types.StructType, Size: 16},
	}
	for name, td := range ok {
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, []*types.TypeDescriptor{td}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var rcif types.CallInterface
		if err := PrepareCallInterface(&rcif, types.DefaultCall, td, nil); err != nil {
			t.Errorf("%s as result: %v", name, err)
		}
	}

	// The size limit itself: 1 GiB is a valid layout (the stack limit of the
	// call path is checked separately), one byte more is not.
	if r := checkLayout(&types.TypeDescriptor{Kind: types.StructType, Size: 1 << 30, Alignment: 8}); r != "" {
		t.Errorf("1 GiB struct: %s", r)
	}
	if r := checkLayout(&types.TypeDescriptor{Kind: types.StructType, Size: 1<<30 + 1, Alignment: 1}); r == "" {
		t.Error("1 GiB + 1 struct accepted")
	}
}

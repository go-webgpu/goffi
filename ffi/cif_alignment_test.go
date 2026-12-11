// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (amd64 || arm64) && (linux || darwin || freebsd || windows)

package ffi

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-webgpu/goffi/types"
)

func prepareNoPanic(ret *types.TypeDescriptor, args ...*types.TypeDescriptor) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	var cif types.CallInterface
	return PrepareCallInterface(&cif, types.DefaultCall, ret, args)
}

// A nil member is a *TypeValidationError also when PrepareCallInterface
// computes the struct's size (it dereferenced the member first).
func TestPrepare_NilMemberInComputedStruct(t *testing.T) {
	mk := func() *types.TypeDescriptor {
		return &types.TypeDescriptor{Kind: types.StructType,
			Members: []*types.TypeDescriptor{types.UInt32TypeDescriptor, nil}}
	}
	nested := &types.TypeDescriptor{Kind: types.StructType, Members: []*types.TypeDescriptor{mk()}}
	for name, err := range map[string]error{
		"argument": prepareNoPanic(types.VoidTypeDescriptor, mk()),
		"result":   prepareNoPanic(mk()),
		"nested":   prepareNoPanic(types.VoidTypeDescriptor, nested),
	} {
		var tv *TypeValidationError
		if !errors.As(err, &tv) {
			t.Errorf("%s: err = %v, want *TypeValidationError", name, err)
		}
	}
}

// A nil member of a struct filled in by hand (Size already set) is also a
// *TypeValidationError: PrepareCallInterface walks such a struct's members to
// lay out the Size 0 structs inside it, and must skip the nil one rather than
// dereference it, so that the layout check can report it.
func TestPrepare_NilMemberInHandFilledStruct(t *testing.T) {
	mk := func() *types.TypeDescriptor {
		return &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 4,
			Members: []*types.TypeDescriptor{types.UInt32TypeDescriptor, nil}}
	}
	nested := &types.TypeDescriptor{Kind: types.StructType, Size: 8, Alignment: 4,
		Members: []*types.TypeDescriptor{mk()}}
	for name, err := range map[string]error{
		"argument": prepareNoPanic(types.VoidTypeDescriptor, mk()),
		"result":   prepareNoPanic(mk()),
		"nested":   prepareNoPanic(types.VoidTypeDescriptor, nested),
	} {
		var tv *TypeValidationError
		if !errors.As(err, &tv) {
			t.Errorf("%s: err = %v, want *TypeValidationError", name, err)
		} else if !strings.Contains(err.Error(), "nil") {
			t.Errorf("%s: err = %v, want it to name the nil member", name, err)
		}
	}
}

// A member whose Alignment is 0 ("not given") is laid out at the natural
// alignment of its kind, as C does: align(x, 0) used to return 0, which reset
// the running size and computed {uint32; int32} as 4 bytes.
func TestPrepare_AlignmentZeroMembersUseNaturalAlignment(t *testing.T) {
	for _, c := range []struct {
		name            string
		members         []*types.TypeDescriptor
		size, alignment uintptr
	}{
		{"uint32, int32 without alignment", []*types.TypeDescriptor{
			types.UInt32TypeDescriptor, {Kind: types.SInt32Type, Size: 4}}, 8, 4},
		{"int8, int32 both without alignment", []*types.TypeDescriptor{
			{Kind: types.SInt8Type, Size: 1}, {Kind: types.SInt32Type, Size: 4}}, 8, 4},
		{"uint32, 4-byte blob without alignment", []*types.TypeDescriptor{
			types.UInt32TypeDescriptor, {Kind: types.StructType, Size: 4}}, 8, 4},
		{"int32, uint8[3] as one member, uint8", []*types.TypeDescriptor{
			types.SInt32TypeDescriptor, {Kind: types.UInt8Type, Size: 3}, types.UInt8TypeDescriptor}, 8, 4},
		{"double without alignment, uint8", []*types.TypeDescriptor{
			{Kind: types.DoubleType, Size: 8}, types.UInt8TypeDescriptor}, 16, 8},
	} {
		td := &types.TypeDescriptor{Kind: types.StructType, Members: c.members}
		if err := prepareNoPanic(types.VoidTypeDescriptor, td); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if td.Size != c.size || td.Alignment != c.alignment {
			t.Errorf("%s: size %d alignment %d, want %d and %d", c.name, td.Size, td.Alignment, c.size, c.alignment)
		}
	}
}

// PrepareCallInterface may fill in a descriptor's alignment (arm64 does); the
// value it leaves must pass its own validation, so the descriptor can be used
// again. arm64 used to store the size, 3, as the alignment of uint8_t[3].
func TestPrepare_DescriptorReusedAcrossPrepare(t *testing.T) {
	rgb := &types.TypeDescriptor{Kind: types.UInt8Type, Size: 3}
	s := &types.TypeDescriptor{Kind: types.StructType, Size: 4,
		Members: []*types.TypeDescriptor{rgb, types.UInt8TypeDescriptor}}
	for i := 1; i <= 2; i++ {
		if err := prepareNoPanic(types.VoidTypeDescriptor, s); err != nil {
			t.Fatalf("PrepareCallInterface #%d: %v (struct alignment %d, member %d)", i, err, s.Alignment, rgb.Alignment)
		}
	}
}

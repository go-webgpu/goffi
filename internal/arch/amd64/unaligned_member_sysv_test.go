// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd || netbsd)

package amd64

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

// A packed {uint8_t; float v[2];}: the array starts at offset 1, so every
// element is misaligned and the struct goes in memory.
func TestUnalignedArrayMemberGoesInMemory(t *testing.T) {
	st := &types.TypeDescriptor{Size: 9, Alignment: 1, Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.UInt8TypeDescriptor, {Size: 8, Alignment: 1, Kind: types.FloatType}}}
	if !sysvHasUnalignedMember(st) {
		t.Error("sysvHasUnalignedMember = false, want true")
	}
	if _, _, memory := sysvClasses(st); !memory {
		t.Error("sysvClasses: memory = false, want true")
	}
	if got := classifyReturnAMD64(st, types.UnixCallingConvention); got != types.ReturnViaPointer {
		t.Errorf("classifyReturnAMD64 = %d, want ReturnViaPointer", got)
	}
}

// sysvRetInMemory answers from the Flags PrepareCallInterface sets, so a
// prepared small struct return does not walk its members on every call; a
// CallInterface with Flags 0 falls back to the walk.
func TestSysvRetInMemoryUsesPreparedFlags(t *testing.T) {
	packed := &types.TypeDescriptor{Size: 5, Alignment: 1, Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.UInt8TypeDescriptor, types.SInt32TypeDescriptor}}
	natural := &types.TypeDescriptor{Size: 16, Alignment: 8, Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}}
	big := &types.TypeDescriptor{Size: 24, Alignment: 8, Kind: types.StructType}

	if !sysvRetInMemory(&types.CallInterface{ReturnType: packed, Flags: types.ReturnViaPointer}) {
		t.Error("packed struct with ReturnViaPointer: want true")
	}
	if !sysvRetInMemory(&types.CallInterface{ReturnType: packed}) {
		t.Error("packed struct with Flags 0: want true from the member walk")
	}
	if sysvRetInMemory(&types.CallInterface{ReturnType: natural, Flags: types.ReturnStRaxRdx}) {
		t.Error("natural 16-byte struct with ReturnStRaxRdx: want false")
	}
	if sysvRetInMemory(&types.CallInterface{ReturnType: natural}) {
		t.Error("natural 16-byte struct with Flags 0: want false from the member walk")
	}
	if !sysvRetInMemory(&types.CallInterface{ReturnType: big}) {
		t.Error("24-byte struct: want true")
	}
	if sysvRetInMemory(&types.CallInterface{ReturnType: types.SInt64TypeDescriptor, Flags: types.ReturnViaPointer}) {
		t.Error("scalar return: want false")
	}
}

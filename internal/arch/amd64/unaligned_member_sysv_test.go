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

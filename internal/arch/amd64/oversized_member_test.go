// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64

package amd64

import (
	"testing"
	"time"

	"github.com/go-webgpu/goffi/types"
)

// The System V classification must not depend on a member's declared size.
// It once expanded a scalar member into Size/alignment elements, so a 16-byte
// struct whose member declared Size 1<<40 never finished classifying. A
// hand-filled CallInterface reaches the classification without the size
// checks of PrepareCallInterface.
func TestClassify_OversizedMemberReturnsPromptly(t *testing.T) {
	for _, kind := range []types.TypeKind{types.UInt8Type, types.FloatType, types.UInt32Type, types.DoubleType} {
		st := &types.TypeDescriptor{Size: 16, Alignment: 1, Kind: types.StructType,
			Members: []*types.TypeDescriptor{{Size: 1 << 40, Alignment: 1, Kind: kind}}}
		done := make(chan struct{})
		go func() {
			defer close(done)
			sysvHasUnalignedMember(st)
			classifyEightbyte(st, 0, 8)
			classifyEightbyte(st, 8, 16)
			classifyArgumentAMD64(st, types.UnixCallingConvention)
			classifyReturnAMD64(st, types.UnixCallingConvention)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("kind %d: classifying a struct with a 1<<40-byte member did not finish within 5s", kind)
		}
	}
}

// An array member is classified element by element without visiting each
// one: a float array covering both eightbytes makes both SSE, and an integer
// array that only reaches into the second makes that one INTEGER.
func TestClassifyEightbyte_ArrayMemberByRange(t *testing.T) {
	f4 := &types.TypeDescriptor{Size: 16, Alignment: 4, Kind: types.StructType,
		Members: []*types.TypeDescriptor{{Size: 16, Alignment: 4, Kind: types.FloatType}}}
	if !classifyEightbyte(f4, 0, 8) || !classifyEightbyte(f4, 8, 16) {
		t.Errorf("float[4]: want SSE, SSE")
	}
	// {double d; uint8_t tail[4];}: the bytes start in the second eightbyte.
	mixed := &types.TypeDescriptor{Size: 16, Alignment: 8, Kind: types.StructType,
		Members: []*types.TypeDescriptor{types.DoubleTypeDescriptor, {Size: 4, Alignment: 1, Kind: types.UInt8Type}}}
	if !classifyEightbyte(mixed, 0, 8) || classifyEightbyte(mixed, 8, 16) {
		t.Errorf("{double; uint8_t[4]}: want SSE, INTEGER")
	}
	// {float f[3]; int32_t g;} with f's last element in the second eightbyte.
	f3 := &types.TypeDescriptor{Size: 16, Alignment: 4, Kind: types.StructType,
		Members: []*types.TypeDescriptor{{Size: 12, Alignment: 4, Kind: types.FloatType}, types.SInt32TypeDescriptor}}
	if !classifyEightbyte(f3, 0, 8) || classifyEightbyte(f3, 8, 16) {
		t.Errorf("{float[3]; int32_t}: want SSE, INTEGER")
	}
}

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

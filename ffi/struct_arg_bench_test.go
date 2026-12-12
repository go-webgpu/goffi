// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// benchStructArg calls take_struct_16(struct { int64_t a, b; }) with arg
// describing the 16-byte argument. Every layout here is two INTEGER
// eightbytes, so the C side is the same and only the classification of the
// descriptor differs between them.
func benchStructArg(b *testing.B, arg *types.TypeDescriptor) {
	if structTestLibSkip != "" {
		b.Skip(structTestLibSkip)
	}
	fn, err := GetSymbol(structTestLib, "take_struct_16")
	if err != nil {
		b.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{arg}); err != nil {
		b.Fatal(err)
	}
	var buf [16]byte
	buf[0], buf[8] = 1, 2
	var r int64
	args := []unsafe.Pointer{unsafe.Pointer(&buf)}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := CallFunction(&cif, fn, unsafe.Pointer(&r), args); err != nil {
			b.Fatal(err)
		}
	}
	if r != 3 {
		b.Fatalf("take_struct_16 returned %d, want 3", r)
	}
}

// BenchmarkStructArg16 measures the per-call cost of struct arguments, whose
// eightbyte classes and MEMORY class are decided on every call, against a
// call with scalar arguments only.
func BenchmarkStructArg16(b *testing.B) {
	b.Run("int64x2", func(b *testing.B) {
		benchStructArg(b, &types.TypeDescriptor{Size: 16, Alignment: 8, Kind: types.StructType,
			Members: []*types.TypeDescriptor{types.SInt64TypeDescriptor, types.SInt64TypeDescriptor}})
	})
	b.Run("uint8_buf16", func(b *testing.B) {
		// struct { uint8_t buf[16]; } as one 16-byte UInt8Type member.
		benchStructArg(b, &types.TypeDescriptor{Size: 16, Alignment: 1, Kind: types.StructType,
			Members: []*types.TypeDescriptor{{Size: 16, Alignment: 1, Kind: types.UInt8Type}}})
	})
	b.Run("uint8x16", func(b *testing.B) {
		members := make([]*types.TypeDescriptor, 16)
		for i := range members {
			members[i] = types.UInt8TypeDescriptor
		}
		benchStructArg(b, &types.TypeDescriptor{Size: 16, Alignment: 1, Kind: types.StructType, Members: members})
	})
	b.Run("scalar", func(b *testing.B) {
		if structTestLibSkip != "" {
			b.Skip(structTestLibSkip)
		}
		fn, err := GetSymbol(structTestLib, "int_weighted3")
		if err != nil {
			b.Fatal(err)
		}
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt32TypeDescriptor,
			[]*types.TypeDescriptor{types.SInt32TypeDescriptor, types.SInt32TypeDescriptor, types.SInt32TypeDescriptor}); err != nil {
			b.Fatal(err)
		}
		x, y, z := int32(1), int32(2), int32(3)
		var r int32
		args := []unsafe.Pointer{unsafe.Pointer(&x), unsafe.Pointer(&y), unsafe.Pointer(&z)}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if _, err := CallFunction(&cif, fn, unsafe.Pointer(&r), args); err != nil {
				b.Fatal(err)
			}
		}
	})
}

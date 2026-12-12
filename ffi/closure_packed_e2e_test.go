// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && amd64

package ffi

import (
	"encoding/binary"
	"testing"
	"unsafe"

	archamd64 "github.com/go-webgpu/goffi/internal/arch/amd64"
	"github.com/go-webgpu/goffi/types"
)

// #143: a packed {char; int32_t} has a misaligned member, so it has class
// MEMORY: C passes it on the stack and returns it through a buffer.
// NewCallback can't tell it from a natural 5-byte struct; NewClosure takes
// its descriptor, so it reads the struct from where C put it.
func TestClosureE2E_PackedMisalignedStruct(t *testing.T) {
	pk := &types.TypeDescriptor{Kind: types.StructType, Size: 5, Alignment: 1,
		Members: []*types.TypeDescriptor{types.SInt8TypeDescriptor, types.SInt32TypeDescriptor}}
	if _, _, memory := archamd64.SysVClasses(pk); !memory {
		t.Skip("the call path passes packed structs with misaligned members in registers until #130")
	}
	cif := prepClosure(t, pk, types.SInt64TypeDescriptor, pk, types.SInt64TypeDescriptor)

	var a, b int64
	var c byte
	var i int32
	fn, err := NewClosure(cif, func(ret unsafe.Pointer, args []unsafe.Pointer) {
		a, b = *(*int64)(args[0]), *(*int64)(args[2])
		p := bytesAt(args[1], 5)
		c, i = p[0], int32(binary.LittleEndian.Uint32(p[1:]))
		r := bytesAt(ret, 5)
		r[0] = c + 1
		binary.LittleEndian.PutUint32(r[1:], uint32(i*2))
	})
	if err != nil {
		t.Fatal(err)
	}
	var out [5]byte
	outp := unsafe.Pointer(&out)
	callCFunc(t, "cl_call_packed_misaligned", types.VoidTypeDescriptor, nil,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.PointerTypeDescriptor},
		unsafe.Pointer(&fn), unsafe.Pointer(&outp))
	if a != 11 || b != 22 || c != 'q' || i != -123456 {
		t.Errorf("closure received (%d, {%q, %d}, %d), want (11, {'q', -123456}, 22)", a, c, i, b)
	}
	if got := int32(binary.LittleEndian.Uint32(out[1:])); out[0] != 'r' || got != -246912 {
		t.Errorf("C got {%q, %d}, want {'r', -246912}", out[0], got)
	}
}

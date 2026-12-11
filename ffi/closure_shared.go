// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux || darwin || freebsd || netbsd) && amd64) || (((linux && !android) || darwin || freebsd || netbsd) && arm64)

package ffi

import (
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// Helpers shared by the closure decoders of the platforms that have one.

// alignedBuf returns size zeroed bytes (at least 8) aligned to align.
func alignedBuf(size, align uintptr) unsafe.Pointer {
	size = max(size, 8)
	if align <= 8 {
		return unsafe.Pointer(unsafe.SliceData(make([]uint64, (size+7)/8)))
	}
	b := make([]byte, size+align)
	p := unsafe.Pointer(unsafe.SliceData(b))
	return unsafe.Add(p, (align-uintptr(p)%align)%align)
}

// extendInt sign- or zero-extends the integer of type t in the low bytes of w.
func extendInt(w uintptr, t *types.TypeDescriptor) uintptr {
	switch t.Kind {
	case types.SInt8Type:
		return uintptr(int64(int8(w)))
	case types.UInt8Type:
		return uintptr(uint8(w))
	case types.SInt16Type:
		return uintptr(int64(int16(w)))
	case types.UInt16Type:
		return uintptr(uint16(w))
	case types.SInt32Type, types.IntType:
		return uintptr(int64(int32(w)))
	case types.UInt32Type:
		return uintptr(uint32(w))
	}
	return w
}

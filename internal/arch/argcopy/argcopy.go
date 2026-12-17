// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// Package argcopy holds the copies a call passes by reference: a struct the
// ABI passes as a pointer to a caller-owned copy (AAPCS64 above 16 bytes,
// Win64 at any size but 1, 2, 4 or 8).
//
// The copy must not move while the callee holds its address. A goroutine
// stack can: a callback that re-enters Go may grow it mid-call. Heap memory
// does not move on today's Go (non-compacting GC), so the copies live in a
// heap object taken from a pool, as internal/syscall's argument block does.
// A warm call allocates nothing while the copies fit the inline buffer; a
// larger copy takes a fresh slice from the heap for that call. If a
// compacting GC ever lands, pin Copies.buf for the call.
package argcopy

import (
	"sync"
	"unsafe"
)

// bufBytes holds the copies of a typical call: Metal's dispatch passes two
// 24-byte MTLSize, Vulkan's and WebGPU's by-value descriptors are a few dozen
// bytes. A call needing more takes the rest from the heap.
const bufBytes = 512

// align is the strictest alignment a C argument type has on the supported
// ABIs (long double, __int128).
const align = 16

// Copies is one call's by-reference copies; Get it before placing the
// arguments and Put it once the call has returned.
type Copies struct {
	buf  [bufBytes/8 + align/8]uint64
	used uintptr
	big  [][]byte
}

var pool = sync.Pool{New: func() any { return new(Copies) }}

// Get is an empty Copies.
func Get() *Copies { return pool.Get().(*Copies) }

// Put hands c back; nothing may use a copy it gave after this.
func (c *Copies) Put() {
	clear(c.big)
	c.big = c.big[:0]
	c.used = 0
	pool.Put(c)
}

// Copy copies the n bytes at src to memory aligned to 16 that stays put
// until Put, and returns its address.
func (c *Copies) Copy(src unsafe.Pointer, n uintptr) uintptr {
	base := uintptr(unsafe.Pointer(&c.buf[0]))
	off := (base+c.used+align-1)&^(align-1) - base
	if off+n <= uintptr(len(c.buf))*8 {
		dst := unsafe.Add(unsafe.Pointer(&c.buf[0]), off)
		copy(unsafe.Slice((*byte)(dst), n), unsafe.Slice((*byte)(src), n))
		c.used = off + n
		return uintptr(dst)
	}
	b := make([]byte, n+align)
	p := (uintptr(unsafe.Pointer(&b[0])) + align - 1) &^ (align - 1)
	copy(b[p-uintptr(unsafe.Pointer(&b[0])):], unsafe.Slice((*byte)(src), n))
	c.big = append(c.big, b)
	return p
}

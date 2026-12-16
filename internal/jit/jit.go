// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit

// Package jit runs call bridges: machine code compiled for one call
// signature that loads each argument from avalue into its register or stack
// slot, calls the C function, stores the result in rvalue and returns errno.
// The arch packages generate the code; this package owns the executable
// memory it runs from and the call into it.
//
// A bridge is entered through runtime.cgocall with a pointer to a frame:
//
//	offset 0   fn       the C function
//	offset 8   avalue   &avalue[0]
//	offset 16  rvalue   result memory, or nil
//	offset 24  errnoFn  __errno_location or __error, or 0 to skip errno
//
// It returns the captured errno as a 32-bit value. The frame lives on the
// goroutine stack, which a Go callback made during the C call may move, so
// a bridge reads every frame field before it calls the C function.
package jit

import (
	"os"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Code is a bridge in executable memory.
type Code struct {
	entry uintptr
	chunk *chunk
}

// A chunk is a block of memory that bridges are written into. It is
// writable until the first call through any of its bridges, which seals it:
// from then on it is read-execute only, and new bridges go to a new chunk.
// Bridges prepared together, as when a library prepares all of its
// functions at load time, share one chunk.
type chunk struct {
	mem   []byte
	used  int
	state atomic.Int32
	spans [][2]int // start and end offset of each bridge
}

const (
	open int32 = iota
	sealed
	failed
)

// maxMapped caps the bytes of chunks mapped, which are never unmapped: a
// bridge lives as long as the process, since a call through it may be
// running on another thread at any time. Identical code shares one bridge,
// and a bridge takes 50 to 400 bytes, so the bridges of one library's
// signatures stay in a few pages. A program that keeps preparing new
// signatures after calling through earlier ones maps a page for each until
// the cap, 1024 signatures with 4 KiB pages; new signatures then keep the
// generic path.
const maxMapped = 4 << 20

var (
	mu       sync.Mutex
	current  *chunk
	mapped   int
	installs = map[string]*Code{}
	enabled  = Supported && os.Getenv("GOFFI_JIT") != "0"
)

// Install returns code in executable memory, shared with identical code
// installed before. It returns nil when bridges are disabled or the
// platform cannot run them; the caller then uses its generic call path.
func Install(code []byte) *Code {
	mu.Lock()
	defer mu.Unlock()
	if !enabled || !validCode(code) {
		return nil
	}
	if c, ok := installs[string(code)]; ok {
		return c
	}
	size := (len(code) + 15) &^ 15
	k := current
	if k == nil || k.state.Load() != open || k.used+size > len(k.mem) {
		n := max(size+chunkHeader, os.Getpagesize())
		if mapped+n > maxMapped {
			return nil
		}
		mem, err := allocExec(n)
		if err != nil {
			return nil
		}
		mapped += n
		k = &chunk{mem: mem, used: chunkHeader}
		current = k
	}
	off := k.used
	copy(k.mem[off:], code)
	k.used += size
	k.spans = append(k.spans, [2]int{off, off + len(code)})
	c := &Code{entry: uintptr(unsafe.Pointer(&k.mem[off])), chunk: k}
	installs[string(code)] = c
	return c
}

// sealChunk is sealExec; a test makes it fail.
var sealChunk = sealExec

// seal makes k executable and reports whether it is.
func (k *chunk) seal() bool {
	mu.Lock()
	defer mu.Unlock()
	if k.state.Load() == open {
		if err := sealChunk(k); err != nil {
			// The platform refuses executable memory (an SELinux execmem
			// denial, Windows Arbitrary Code Guard): stop compiling bridges.
			k.state.Store(failed)
			enabled = false
		} else {
			k.state.Store(sealed)
		}
	}
	return k.state.Load() == sealed
}

type frame struct {
	fn      unsafe.Pointer
	avalue  *unsafe.Pointer
	rvalue  unsafe.Pointer
	errnoFn uintptr
}

//go:linkname runtime_cgocall runtime.cgocall
//go:noescape
func runtime_cgocall(fn uintptr, arg unsafe.Pointer) int32

// escaped and never make Call's rvalue and avalue escape; see Call.
var (
	escaped struct {
		rvalue unsafe.Pointer
		avalue []unsafe.Pointer
	}
	never bool
)

// Call calls fn through c and returns the errno captured right after it. It
// reports false without calling when c cannot run: an argument pointer is
// nil, which the generic call path turns into a Go panic, or c's memory
// could not be made executable.
//
// rvalue and avalue escape, so the memory they reach is on the heap, which
// does not move while C uses it, as with CallFunction. Only the frame stays
// on the goroutine stack, and a bridge is done with it before the C call.
func Call(c *Code, fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer, errnoFn uintptr) (uintptr, bool) {
	if never {
		escaped.rvalue, escaped.avalue = rvalue, avalue
	}
	for _, p := range avalue {
		if p == nil {
			return 0, false
		}
	}
	switch c.chunk.state.Load() {
	case sealed:
	case open:
		if !c.chunk.seal() {
			return 0, false
		}
	default:
		return 0, false
	}
	f := frame{fn: fn, avalue: unsafe.SliceData(avalue), rvalue: rvalue, errnoFn: errnoFn}
	errno := runtime_cgocall(c.entry, unsafe.Pointer(&f))
	return uintptr(uint32(errno)), true
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && arm64

package ffi

import (
	"sync"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestStructByReferenceSurvivesACallback passes a 24-byte struct by
// reference to a C function that calls back into Go before reading it. The
// callback grows the goroutine's stack and makes a by-reference call of its
// own, so the copy the outer call handed C must neither move with the stack
// nor be reused by the nested call. The stack segments the goroutine left are
// then reused and overwritten, so a copy left in one reads wrong.
func TestStructByReferenceSurvivesACallback(t *testing.T) {
	requireStructLib(t)
	inner, err := GetSymbol(structTestLib, "take_bytes24")
	if err != nil {
		t.Fatal(err)
	}
	var innerCIF types.CallInterface
	if err := PrepareCallInterface(&innerCIF, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{bytesStruct(24)}); err != nil {
		t.Fatal(err)
	}
	innerVal := bytesPattern(24, 200)

	cb := NewCallback(func(int64) int64 {
		var got int64
		if _, err := CallFunction(&innerCIF, inner, unsafe.Pointer(&got),
			[]unsafe.Pointer{unsafe.Pointer(&innerVal[0])}); err != nil {
			t.Error(err)
		}
		n := growStack(1 << 12)
		poisonFreedStacks()
		return got + int64(n)
	})

	val := bytesPattern(24, 17)
	want := bytesHash(val)*1000003 + bytesHash(innerVal)
	var result int64
	callCFunc(t, "take_bytes24_after", types.SInt64TypeDescriptor, unsafe.Pointer(&result),
		[]*types.TypeDescriptor{bytesStruct(24), types.PointerTypeDescriptor},
		unsafe.Pointer(&val[0]), unsafe.Pointer(&cb))
	if result != want {
		t.Errorf("take_bytes24_after = %d, want %d", result, want)
	}
}

// poisonFreedStacks runs goroutines whose stacks grow through every size a
// freed segment can have and fill each frame with 0xA5, so memory a goroutine
// stack gave back no longer holds what it held.
func poisonFreedStacks() {
	var wg sync.WaitGroup
	for depth := 1; depth <= 256; depth *= 2 {
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				poisonFrames(depth)
			}()
		}
	}
	wg.Wait()
}

//go:noinline
func poisonFrames(n int) byte {
	var pad [1024]byte
	for i := range pad {
		pad[i] = 0xA5
	}
	if n == 0 {
		return pad[0]
	}
	return poisonFrames(n-1) ^ pad[n%len(pad)] ^ 0xA5
}

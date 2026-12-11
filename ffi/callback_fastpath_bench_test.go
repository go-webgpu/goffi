// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"sync"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// Callbacks invoked from C, b.N times in one C loop (cb_fp_loop2 and
// cb_fp_loop in testdata/structtest.c), so the time per op is one whole
// C-to-Go-to-C round trip and nothing else. The callbacks are registered
// once: the registry never shrinks and a benchmark function runs many times.

var benchSink uintptr

var fromCBenchmarks = sync.OnceValue(func() []struct {
	name, caller string
	cb           uintptr
} {
	return []struct {
		name, caller string
		cb           uintptr
	}{
		{"uintptr2_uintptr", "cb_fp_loop2", NewCallback(func(a, b uintptr) uintptr { return a + b })},
		{"uintptr3_void", "cb_fp_loop", NewCallback(func(a, b, c uintptr) { benchSink = a + b + c })},
		{"uintptr5_void", "cb_fp_loop", NewCallback(func(a, b, c, d, e uintptr) { benchSink = a + b + c + d + e })},
		{"ptr2_int32", "cb_fp_loop", NewCallback(func(a, b unsafe.Pointer) int32 {
			if uintptr(a) < uintptr(b) {
				return -1
			}
			return 1
		})},
		{"float64_float64", "cb_fp_loop", NewCallback(func(x float64) float64 { return x * 2 })},
		// Not a fast-path signature: the reflect path, for reference.
		{"int64x2_int64_reflect", "cb_fp_loop2", NewCallback(func(a, b int64) int64 { return a + b })},
	}
})

func BenchmarkCallbackFromC(b *testing.B) {
	if structTestLib == nil {
		b.Skip("C test library not available: " + structTestLibSkip)
	}
	for _, bm := range fromCBenchmarks() {
		b.Run(bm.name, func(b *testing.B) {
			sym, err := GetSymbol(structTestLib, bm.caller)
			if err != nil {
				b.Fatal(err)
			}
			var cif types.CallInterface
			if err := PrepareCallInterface(&cif, types.DefaultCall, types.UInt64TypeDescriptor,
				[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.UInt64TypeDescriptor}); err != nil {
				b.Fatal(err)
			}
			cb, n := bm.cb, uint64(b.N)
			var sum uint64
			b.ReportAllocs()
			b.ResetTimer()
			if _, err := CallFunction(&cif, sym, unsafe.Pointer(&sum),
				[]unsafe.Pointer{unsafe.Pointer(&cb), unsafe.Pointer(&n)}); err != nil {
				b.Fatal(err)
			}
		})
	}
}

var wrapBenchCallback = sync.OnceValue(func() uintptr {
	return NewCallback(func(a, b uintptr) uintptr { return a + b })
})

// callbackWrap alone for a fast-path signature, as BenchmarkCallbackInvoke
// measures it for func(int, int) int: no trampoline, no cgocallback.
func BenchmarkCallbackWrapUintptr2(b *testing.B) {
	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 10
	frame[callbackIntRegIndex(1)] = 20
	args := &callbackArgs{index: callbackIndex(wrapBenchCallback()), args: unsafe.Pointer(&frame)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		callbackWrap(args)
	}
	if args.result != 30 {
		b.Fatalf("result %d, want 30", args.result)
	}
}

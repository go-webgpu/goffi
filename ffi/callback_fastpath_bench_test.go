// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"sync"
	"testing"
	"unsafe"
)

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

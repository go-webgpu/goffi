// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && (amd64 || arm64)

package ffi

// Benchmarks for callbacks from C into Go. In each, one C function from the
// test library (testdata/structtest.c, cbx_loop_*) calls the callback b.N
// times, so ns/op is the cost of one callback, with no Go -> C call in it.
// Each runs for the direct fast path NewCallback takes for these signatures
// (fast) and for the reflect path (reflect).
//
// To compare two commits, see scripts/bench-callbacks.sh.

import (
	"sync"
	"testing"
	"unsafe"
)

// benchCallbacks registers each benchmark's callback once: a benchmark
// function runs several times, and callback slots are never freed.
var benchCallbacks = struct {
	sync.Mutex
	m map[string]uintptr
}{m: map[string]uintptr{}}

func benchCallback(name string, register func() uintptr) uintptr {
	benchCallbacks.Lock()
	defer benchCallbacks.Unlock()
	cb, ok := benchCallbacks.m[name]
	if !ok {
		cb = register()
		benchCallbacks.m[name] = cb
	}
	return cb
}

func benchU2(a, b uintptr) uintptr { return a ^ b }

func benchF1(x float64) float64 { return x * 0.5 }

var benchVoidCalls int

func benchVoid() { benchVoidCalls++ }

// BenchmarkCallbackFromC is one callback from C, per signature:
//
//	u2    func(uintptr, uintptr) uintptr   two integer registers
//	f1    func(float64) float64            a float register
//	void  func()                           no arguments or result
//	u8    func(uintptr x8) uintptr         the 7th and 8th on the stack (amd64)
func BenchmarkCallbackFromC(b *testing.B) {
	sigs := []struct {
		name, loop string
		fn         any
	}{
		{"u2", "cbx_loop_u2", benchU2},
		{"f1", "cbx_loop_f1", benchF1},
		{"void", "cbx_loop_v0", benchVoid},
		{"u8", "cbx_loop_u8", cbxU8Sum},
	}
	for _, s := range sigs {
		for _, k := range callbackKinds {
			b.Run(s.name+"/"+k.name, func(b *testing.B) {
				cb := benchCallback(s.name+"/"+k.name, func() uintptr { return k.register(s.fn) })
				// The loops return different types; a uint64 result slot
				// holds any of them, and void ignores it.
				loop := newCFn(b, s.loop, tU64, tPtr, tI64)
				var r uint64
				n := int64(b.N)
				b.ReportAllocs()
				b.ResetTimer()
				loop.call(b, unsafe.Pointer(&r), unsafe.Pointer(&cb), unsafe.Pointer(&n))
			})
		}
	}
}

// BenchmarkCallbackFromCParallel is the u2 callback from C on every P at
// once: each op is one C call making 100 callbacks, and ns/callback is the
// wall time per callback across all of them.
func BenchmarkCallbackFromCParallel(b *testing.B) {
	const perCall = 100
	for _, k := range callbackKinds {
		b.Run(k.name, func(b *testing.B) {
			cb := benchCallback("parallel/"+k.name, func() uintptr { return k.register(benchU2) })
			loop := newCFn(b, "cbx_loop_u2", tU64, tPtr, tI64)
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				n := int64(perCall)
				var r uint64
				for pb.Next() {
					loop.call(b, unsafe.Pointer(&r), unsafe.Pointer(&cb), unsafe.Pointer(&n))
				}
			})
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*perCall), "ns/callback")
		})
	}
}

// BenchmarkCallbackFromCThread is the u2 callback from a thread C created,
// which the Go runtime has not seen: the first callback binds it to an M.
// The thread's start and join are counted once per run, not per callback.
func BenchmarkCallbackFromCThread(b *testing.B) {
	for _, k := range callbackKinds {
		b.Run(k.name, func(b *testing.B) {
			cb := benchCallback("cthread/"+k.name, func() uintptr { return k.register(benchU2) })
			loop := newCFn(b, "cbx_loop_u2_cthread", tU64, tPtr, tI64)
			var r uint64
			n := int64(b.N)
			b.ReportAllocs()
			b.ResetTimer()
			loop.call(b, unsafe.Pointer(&r), unsafe.Pointer(&cb), unsafe.Pointer(&n))
		})
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// The callback fast paths (callback_fastpath.go) must be indistinguishable
// from the reflect path. Every fast-path signature is registered twice, once
// on each path, and called by C (cb_fp_call_int, cb_fp_call_flt in
// testdata/structtest.c) with the same register and stack words; the
// arguments the Go function saw and the bits C read back from both return
// registers must be the same.

// fpSig is one fast-path signature: its type as reflect prints it and a
// function of that type which records its arguments in *rec and returns a
// value computed from them.
type fpSig struct {
	typ string
	mk  func(rec *string) any
}

func fpRec(args ...any) string { return fmt.Sprintf("%#v", args) }

var fpSigs = []fpSig{
	{"func()", func(rec *string) any {
		return func() { *rec = fpRec() }
	}},
	{"func() uintptr", func(rec *string) any {
		return func() uintptr { *rec = fpRec(); return 0xFEDCBA9876543210 }
	}},
	{"func(uintptr)", func(rec *string) any {
		return func(a uintptr) { *rec = fpRec(a) }
	}},
	{"func(uintptr) uintptr", func(rec *string) any {
		return func(a uintptr) uintptr { *rec = fpRec(a); return a }
	}},
	{"func(uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr) { *rec = fpRec(a, b) }
	}},
	{"func(uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr) uintptr { *rec = fpRec(a, b); return a ^ b<<1 }
	}},
	{"func(uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr) { *rec = fpRec(a, b, c) }
	}},
	{"func(uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr) uintptr { *rec = fpRec(a, b, c); return a ^ b<<1 ^ c<<2 }
	}},
	{"func(uintptr, uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr) { *rec = fpRec(a, b, c, d) }
	}},
	{"func(uintptr, uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr) uintptr {
			*rec = fpRec(a, b, c, d)
			return a ^ b<<1 ^ c<<2 ^ d<<3
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr) { *rec = fpRec(a, b, c, d, e) }
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr) uintptr {
			*rec = fpRec(a, b, c, d, e)
			return a ^ b<<1 ^ c<<2 ^ d<<3 ^ e<<4
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr) { *rec = fpRec(a, b, c, d, e, f) }
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr) uintptr {
			*rec = fpRec(a, b, c, d, e, f)
			return a ^ b<<1 ^ c<<2 ^ d<<3 ^ e<<4 ^ f<<5
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr, g uintptr) {
			*rec = fpRec(a, b, c, d, e, f, g)
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr, g uintptr) uintptr {
			*rec = fpRec(a, b, c, d, e, f, g)
			return a ^ b<<1 ^ c<<2 ^ d<<3 ^ e<<4 ^ f<<5 ^ g<<6
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr)", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr, g uintptr, h uintptr) {
			*rec = fpRec(a, b, c, d, e, f, g, h)
		}
	}},
	{"func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr", func(rec *string) any {
		return func(a uintptr, b uintptr, c uintptr, d uintptr, e uintptr, f uintptr, g uintptr, h uintptr) uintptr {
			*rec = fpRec(a, b, c, d, e, f, g, h)
			return a ^ b<<1 ^ c<<2 ^ d<<3 ^ e<<4 ^ f<<5 ^ g<<6 ^ h<<7
		}
	}},
	{"func(unsafe.Pointer)", func(rec *string) any {
		return func(a unsafe.Pointer) { *rec = fpRec(a) }
	}},
	{"func(unsafe.Pointer) uintptr", func(rec *string) any {
		return func(a unsafe.Pointer) uintptr { *rec = fpRec(a); return uintptr(a) }
	}},
	{"func(unsafe.Pointer) unsafe.Pointer", func(rec *string) any {
		return func(a unsafe.Pointer) unsafe.Pointer { *rec = fpRec(a); return a }
	}},
	{"func(unsafe.Pointer) int32", func(rec *string) any {
		return func(a unsafe.Pointer) int32 { *rec = fpRec(a); return int32(uintptr(a)) }
	}},
	{"func(unsafe.Pointer) bool", func(rec *string) any {
		return func(a unsafe.Pointer) bool { *rec = fpRec(a); return uintptr(a)&1 != 0 }
	}},
	{"func(unsafe.Pointer, unsafe.Pointer)", func(rec *string) any {
		return func(a unsafe.Pointer, b unsafe.Pointer) { *rec = fpRec(a, b) }
	}},
	{"func(unsafe.Pointer, unsafe.Pointer) int32", func(rec *string) any {
		return func(a unsafe.Pointer, b unsafe.Pointer) int32 { *rec = fpRec(a, b); return int32(uintptr(b)) }
	}},
	{"func(unsafe.Pointer, uintptr) int32", func(rec *string) any {
		return func(a unsafe.Pointer, b uintptr) int32 { *rec = fpRec(a, b); return int32(b) }
	}},
	{"func(unsafe.Pointer, unsafe.Pointer, unsafe.Pointer) int32", func(rec *string) any {
		return func(a unsafe.Pointer, b unsafe.Pointer, c unsafe.Pointer) int32 {
			*rec = fpRec(a, b, c)
			return int32(uintptr(c))
		}
	}},
	{"func(int32)", func(rec *string) any {
		return func(a int32) { *rec = fpRec(a) }
	}},
	{"func(int32) int32", func(rec *string) any {
		return func(a int32) int32 { *rec = fpRec(a); return a }
	}},
	{"func(int32, unsafe.Pointer)", func(rec *string) any {
		return func(a int32, b unsafe.Pointer) { *rec = fpRec(a, b) }
	}},
	{"func(uintptr) bool", func(rec *string) any {
		return func(a uintptr) bool { *rec = fpRec(a); return a&1 != 0 }
	}},
	{"func(float64) float64", func(rec *string) any {
		return func(a float64) float64 { *rec = fpRec(math.Float64bits(a)); return a * -1.5 }
	}},
	{"func(float64, unsafe.Pointer) float64", func(rec *string) any {
		return func(a float64, b unsafe.Pointer) float64 {
			*rec = fpRec(math.Float64bits(a), b)
			return a + float64(uintptr(b)&0xff)
		}
	}},
	{"func(float32) float32", func(rec *string) any {
		return func(a float32) float32 { *rec = fpRec(math.Float32bits(a)); return -a }
	}},
}

// fpWords is what C passes: eight integer words and the raw bits of eight
// doubles.
type fpWords struct {
	name string
	ints [8]uint64
	flts [8]uint64
}

// fpTargets gives the pointer arguments real addresses to point at.
var fpTargets [8]int64

func fpVectors() []fpWords {
	var vs []fpWords

	addr := fpWords{name: "addresses"}
	for i := range addr.ints {
		addr.ints[i] = uint64(uintptr(unsafe.Pointer(&fpTargets[i])))
		addr.flts[i] = math.Float64bits(float64(i)*1.25 - 2.5)
	}
	vs = append(vs, addr)

	// Bits above the low 32 set, and the low 32 a negative int32: a narrow
	// argument must not see them, a narrow result must be extended over them.
	// As a float32 each float word is i+0.5 under garbage upper bits.
	dirty := fpWords{name: "dirty-upper-bits"}
	for i := range dirty.ints {
		dirty.ints[i] = 0xDEADBEEF80000001 + uint64(i)*0x0000010100010103
		dirty.flts[i] = 0xCAFEBABE00000000 | uint64(math.Float32bits(float32(i)+0.5))
	}
	vs = append(vs, dirty)

	// Edge values, rotated so each reaches the first argument. None is a
	// small non-zero number: a pointer argument below the first page would
	// trip the runtime's invalid-pointer check if the stack moved.
	ints := [8]uint64{0, ^uint64(0), 0xFFFFFFFF, 0x80000000, 0x7FFFFFFF, 1 << 63, 1 << 32, 0xFFFFFFFF00000000}
	flts := [8]uint64{
		math.Float64bits(math.Copysign(0, -1)), 0x7FF8000000000001, math.Float64bits(math.Inf(1)), 1,
		0x123456787FC00001, math.Float64bits(math.MaxFloat64), math.Float64bits(-1), 0,
	}
	for rot := range 8 {
		v := fpWords{name: fmt.Sprintf("edges-rot%d", rot)}
		for i := range 8 {
			v.ints[i] = ints[(i+rot)%8]
			v.flts[i] = flts[(i+rot)%8]
		}
		vs = append(vs, v)
	}
	return vs
}

// fpCall has C call cb with w and returns the integer and the float return
// register.
func fpCall(t *testing.T, cb uintptr, w *fpWords) (intReg, fltReg uint64) {
	t.Helper()
	ptr := types.PointerTypeDescriptor
	ints, flts := unsafe.Pointer(&w.ints), unsafe.Pointer(&w.flts)
	argTypes := []*types.TypeDescriptor{ptr, ptr, ptr}
	callCFunc(t, "cb_fp_call_int", types.UInt64TypeDescriptor, unsafe.Pointer(&intReg), argTypes,
		unsafe.Pointer(&cb), unsafe.Pointer(&ints), unsafe.Pointer(&flts))
	callCFunc(t, "cb_fp_call_flt", types.UInt64TypeDescriptor, unsafe.Pointer(&fltReg), argTypes,
		unsafe.Pointer(&cb), unsafe.Pointer(&ints), unsafe.Pointer(&flts))
	return intReg, fltReg
}

// fpPair is one signature registered on both paths. The registry never
// shrinks, so the pairs are made once per process (go test -count=N).
type fpPair struct {
	fast, slow       uintptr
	fastRec, slowRec *string
}

var fpPairs = sync.OnceValue(func() []fpPair {
	pairs := make([]fpPair, len(fpSigs))
	for i, s := range fpSigs {
		p := fpPair{fastRec: new(string), slowRec: new(string)}
		p.fast = NewCallback(s.mk(p.fastRec))
		p.slow = newCallback(s.mk(p.slowRec), false)
		pairs[i] = p
	}
	return pairs
})

func TestCallbackFastPath_MatchesReflect(t *testing.T) {
	requireStructLib(t)
	pairs := fpPairs()
	for i, s := range fpSigs {
		t.Run(s.typ, func(t *testing.T) {
			p := pairs[i]
			if got := reflect.TypeOf(s.mk(new(string))).String(); got != s.typ {
				t.Fatalf("table entry is a %s", got)
			}
			if !callbackIsFast(p.fast) {
				t.Fatal("NewCallback did not take the fast path")
			}
			if callbackIsFast(p.slow) {
				t.Fatal("newCallback(fn, false) took the fast path")
			}
			for _, w := range fpVectors() {
				*p.fastRec, *p.slowRec = "unset", "unset"
				fastInt, fastFlt := fpCall(t, p.fast, &w)
				slowInt, slowFlt := fpCall(t, p.slow, &w)
				if *p.fastRec != *p.slowRec {
					t.Errorf("%s: arguments differ:\n fast    %s\n reflect %s", w.name, *p.fastRec, *p.slowRec)
				}
				if *p.fastRec == "unset" {
					t.Errorf("%s: the callback did not run", w.name)
				}
				if fastInt != slowInt {
					t.Errorf("%s: integer return register differs: fast %#x, reflect %#x", w.name, fastInt, slowInt)
				}
				if fastFlt != slowFlt {
					t.Errorf("%s: float return register differs: fast %#x, reflect %#x", w.name, fastFlt, slowFlt)
				}
			}
		})
	}
}

// Every case of the type switch has an entry in fpSigs, so a fast path added
// without a test fails here.
func TestCallbackFastPath_TableCoversSwitch(t *testing.T) {
	src, err := os.ReadFile("callback_fastpath.go")
	if err != nil {
		t.Fatal(err)
	}
	tested := map[string]bool{}
	for _, s := range fpSigs {
		if tested[s.typ] {
			t.Errorf("%s is in fpSigs twice", s.typ)
		}
		tested[s.typ] = true
	}
	cases := regexp.MustCompile(`(?m)^\tcase (func\(.*):$`).FindAllSubmatch(src, -1)
	for _, c := range cases {
		if !tested[string(c[1])] {
			t.Errorf("fast path %s has no entry in fpSigs", c[1])
		}
	}
	if len(cases) != len(fpSigs) {
		t.Errorf("the type switch has %d cases, fpSigs %d entries", len(cases), len(fpSigs))
	}
}

// Known answers, so that the two paths agreeing on a wrong value would show.
func TestCallbackFastPath_KnownValues(t *testing.T) {
	requireStructLib(t)
	w := fpWords{
		ints: [8]uint64{0xDEADBEEF80000001, 2, 3, 4, 5, 6, 7, 8},
		flts: [8]uint64{0xCAFEBABE00000000 | uint64(math.Float32bits(2.5))},
	}

	var gotI int32
	cb := NewCallback(func(a int32) int32 { gotI = a; return a })
	if !callbackIsFast(cb) {
		t.Fatal("func(int32) int32 is not on the fast path")
	}
	if r, _ := fpCall(t, cb, &w); gotI != math.MinInt32+1 || r != 0xFFFFFFFF80000001 {
		t.Errorf("int32: callback got %d, C read %#x; want %d and 0xffffffff80000001", gotI, r, math.MinInt32+1)
	}

	var gotF float32
	cb = NewCallback(func(a float32) float32 { gotF = a; return -a })
	if _, r := fpCall(t, cb, &w); gotF != 2.5 || r != uint64(math.Float32bits(-2.5)) {
		t.Errorf("float32: callback got %v, C read %#x; want 2.5 and %#x", gotF, r, math.Float32bits(-2.5))
	}

	// The seventh and eighth integers are stack words on amd64.
	var got8 [8]uintptr
	cb = NewCallback(func(a, b, c, d, e, f, g, h uintptr) uintptr {
		got8 = [8]uintptr{a, b, c, d, e, f, g, h}
		return g*10 + h
	})
	if !callbackIsFast(cb) {
		t.Fatal("func(8 uintptr) uintptr is not on the fast path")
	}
	if r, _ := fpCall(t, cb, &w); got8 != [8]uintptr{0xDEADBEEF80000001, 2, 3, 4, 5, 6, 7, 8} || r != 78 {
		t.Errorf("8 uintptr: callback got %#x, C read %d; want the words passed and 78", got8, r)
	}

	w.ints[0] = uint64(uintptr(unsafe.Pointer(&fpTargets[3])))
	var gotP unsafe.Pointer
	cb = NewCallback(func(p unsafe.Pointer) bool { gotP = p; return p != nil })
	if r, _ := fpCall(t, cb, &w); gotP != unsafe.Pointer(&fpTargets[3]) || r != 1 {
		t.Errorf("pointer: callback got %p, C read %d; want %p and 1", gotP, r, &fpTargets[3])
	}
}

type (
	fpNamedFunc func(a, b uintptr) uintptr
	fpNamedArg  uintptr
)

// A named func type takes the fast path of its underlying type; a signature
// with a named argument type, or any other signature outside the set, takes
// the reflect path. All of them work.
func TestCallbackFastPath_Selection(t *testing.T) {
	requireStructLib(t)
	w := fpWords{ints: [8]uint64{40, 2, 3, 4, 5, 6, 7, 8}}

	cb := NewCallback(fpNamedFunc(func(a, b uintptr) uintptr { return a + b }))
	if !callbackIsFast(cb) {
		t.Error("a named func(uintptr, uintptr) uintptr type is not on the fast path")
	}
	if r, _ := fpCall(t, cb, &w); r != 42 {
		t.Errorf("named func type: C read %d, want 42", r)
	}

	if callbackIsFast(NewCallback((func(uintptr) uintptr)(nil))) {
		t.Error("a nil func value took a fast path")
	}

	slow := map[string]any{
		"named argument": func(a fpNamedArg, b uintptr) uintptr { return uintptr(a) + b },
		"int64":          func(a, b int64) int64 { return a + b },
		"typed pointer":  func(a *int64, b uintptr) uintptr { return uintptr(unsafe.Pointer(a)) + b },
		"nine arguments": func(a, b, _, _, _, _, _, _, _ uintptr) uintptr { return a + b },
	}
	if runtime.GOARCH == "amd64" { // arm64 callbacks take no struct arguments
		// The struct takes the first two integer registers, like two words.
		slow["struct argument"] = func(s struct{ a, b uint64 }) uint64 { return s.a + s.b }
	}
	for name, fn := range slow {
		cb := NewCallback(fn)
		if callbackIsFast(cb) {
			t.Errorf("%s: took a fast path", name)
		}
		if r, _ := fpCall(t, cb, &w); r != 42 {
			t.Errorf("%s: C read %d, want 42", name, r)
		}
	}
}

// A fast-path callback that calls back into C, which calls it again, five
// deep, and grows the goroutine stack at the bottom: nested callbacks each
// keep their own arguments and result when the stack moves.
func TestCallbackFastPath_ReentrantGrowStack(t *testing.T) {
	requireStructLib(t)
	for _, fast := range []bool{true, false} {
		var cb uintptr
		cb = newCallback(func(depth uintptr) uintptr {
			if depth == 0 {
				return uintptr(growStack(512)) + 100
			}
			var r uint64
			d := uint64(depth - 1)
			callCFunc(t, "cb_fp_reenter", types.UInt64TypeDescriptor, unsafe.Pointer(&r),
				[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.UInt64TypeDescriptor},
				unsafe.Pointer(&cb), unsafe.Pointer(&d))
			return uintptr(r) + depth*1000
		}, fast)
		if callbackIsFast(cb) != fast {
			t.Fatalf("fast=%v: wrong path", fast)
		}
		done := make(chan uint64, 1)
		go func() { // a fresh goroutine has a small stack
			var r uint64
			d := uint64(5)
			callCFunc(t, "cb_fp_reenter", types.UInt64TypeDescriptor, unsafe.Pointer(&r),
				[]*types.TypeDescriptor{types.PointerTypeDescriptor, types.UInt64TypeDescriptor},
				unsafe.Pointer(&cb), unsafe.Pointer(&d))
			done <- r
		}()
		// 100 at the bottom, one per C frame (6), 1000*depth on the way up.
		if got, want := <-done, uint64(100+6+1000*(1+2+3+4+5)); got != want {
			t.Errorf("fast=%v: got %d, want %d", fast, got, want)
		}
	}
	runtime.GC()
}

type fpPanicValue struct{ code int }

// A panic in a callback unwinds through the C frames to the Go caller with
// its value intact, on the fast path as on the reflect path, and callbacks
// keep working afterwards. Only run where that unwinding was observed.
func TestCallbackFastPath_PanicPropagates(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("panicking through C frames was only checked on linux/amd64")
	}
	requireStructLib(t)
	var w fpWords
	for _, fast := range []bool{true, false} {
		value := newCallback(func(uintptr) uintptr { panic(fpPanicValue{code: 7}) }, fast)
		nilDeref := newCallback(func(p unsafe.Pointer) uintptr { return uintptr(*(*int32)(p)) }, fast)
		after := newCallback(func(a, b uintptr) uintptr { return a + b + 1 }, fast)
		for _, cb := range []uintptr{value, nilDeref, after} {
			if callbackIsFast(cb) != fast {
				t.Fatalf("fast=%v: wrong path", fast)
			}
		}

		caught := func(cb uintptr) (r any) {
			defer func() { r = recover() }()
			fpCall(t, cb, &w)
			return nil
		}
		if r := caught(value); r != (fpPanicValue{code: 7}) {
			t.Errorf("fast=%v: recovered %#v, want the value the callback panicked with", fast, r)
		}
		if _, ok := caught(nilDeref).(runtime.Error); !ok {
			t.Errorf("fast=%v: a nil dereference in the callback did not arrive as a runtime.Error", fast)
		}
		if r, _ := fpCall(t, after, &w); r != 1 {
			t.Errorf("fast=%v: a callback after the panics returned %d, want 1", fast, r)
		}
	}
}

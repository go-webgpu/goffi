// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && (amd64 || arm64)

package ffi

import (
	"math"
	"reflect"
	"unsafe"
)

// Callback fast paths: for a fixed set of common signatures NewCallback
// stores a closure that reads the arguments straight from the saved
// registers and calls the Go function directly, with no reflect.Value.Call.
// Every other signature goes through the reflect path of callbackWrap.
//
// The set:
//   - 0 to 8 uintptr arguments, returning nothing or a uintptr: the
//     syscall.NewCallback idiom, and what Objective-C IMPs and Wayland
//     listeners are written as;
//   - unsafe.Pointer shapes C libraries use: the destructor / user-data
//     callback, the pthread start routine, the qsort, bsearch and qsort_r
//     comparators, the (buffer, length) reader;
//   - int32 shapes (signal handler, error callback with a message pointer);
//   - bool-returning predicates;
//   - float64 and float32 functions of one variable, with and without a
//     user-data pointer (integrands).
//
// A signature belongs here only if every argument is a scalar whose place is
// the same on amd64 and arm64: float argument j is frame word j (XMM0-7,
// D0-7), integer argument i is frame word fastInt0+i (RDI..R9 then the first
// stack words on amd64; X0-X7 on arm64). That holds for at most 8 integer and
// 8 float arguments of 8-byte stack slots; on amd64 NewCallback also checks
// it against the placement the reflect path would use (fastPlacementMatches).

// fastPathFunc invokes a callback of a fast-path signature: it decodes the
// arguments from a.args, calls the function and stores its result in
// a.result (left alone for a function with no result, as the reflect path
// leaves it).
type fastPathFunc func(a *callbackArgs)

// fastInt0 is the frame word of the first integer argument; the eight float
// registers come first on both architectures.
const fastInt0 = 8

// fastFrame is the part of the argument block a fast path may read: eight
// float registers, then eight integer argument words.
type fastFrame [fastInt0 + 8]uintptr

// fastPtr reads frame word i as a pointer, without the uintptr to
// unsafe.Pointer conversion checkptr and vet object to (go.dev/issue/58625).
func fastPtr(r *fastFrame, i int) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&r[i]))
}

// fastBool is a bool result as C reads it: 1 or 0 in the whole register.
func fastBool(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// newFastCallback returns the fast path for fn (val is its reflect.Value), or nil
// when its signature has none. A named func type (type Handler func(uintptr))
// is converted to its unnamed underlying type first, which is what the type
// switch matches; named argument or result types stay on the reflect path.
// So does a nil func value: calling it must panic as reflect.Value.Call does.
func newFastCallback(fn any, val reflect.Value) fastPathFunc {
	if val.IsNil() {
		return nil
	}
	if typ := val.Type(); typ.Name() != "" {
		in := make([]reflect.Type, typ.NumIn())
		for i := range in {
			in[i] = typ.In(i)
		}
		out := make([]reflect.Type, typ.NumOut())
		for i := range out {
			out[i] = typ.Out(i)
		}
		fn = val.Convert(reflect.FuncOf(in, out, typ.IsVariadic())).Interface()
	}
	return fastPathFor(fn)
}

// fastPathFor returns the fast path for fn's signature, or nil if it has none:
// a type switch over the fast-path signatures. Integer
// arguments narrower than a register are its low bytes (the upper bits are
// unspecified), a float32 the low 32 bits of its register; an int32 result is
// sign-extended, a float32 result zero-extended, exactly as callbackWrap does.
func fastPathFor(fn any) fastPathFunc {
	// r is the fastFrame: float argument j is r[j], integer argument i is
	// r[fastInt0+i] (r[8] is the first).
	switch f := fn.(type) {
	case func():
		return func(_ *callbackArgs) { f() }
	case func() uintptr:
		return func(a *callbackArgs) { a.result = f() }
	case func(uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8]) }
	case func(uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8]) }
	case func(uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9]) }
	case func(uintptr, uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8], r[9]) }
	case func(uintptr, uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9], r[10]) }
	case func(uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8], r[9], r[10]) }
	case func(uintptr, uintptr, uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9], r[10], r[11]) }
	case func(uintptr, uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8], r[9], r[10], r[11]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9], r[10], r[11], r[12]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8], r[9], r[10], r[11], r[12]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9], r[10], r[11], r[12], r[13]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(r[8], r[9], r[10], r[11], r[12], r[13]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(r[8], r[9], r[10], r[11], r[12], r[13], r[14]) }
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = f(r[8], r[9], r[10], r[11], r[12], r[13], r[14])
		}
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr):
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			f(r[8], r[9], r[10], r[11], r[12], r[13], r[14], r[15])
		}
	case func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = f(r[8], r[9], r[10], r[11], r[12], r[13], r[14], r[15])
		}
	case func(unsafe.Pointer):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(fastPtr(r, 8)) }
	case func(unsafe.Pointer) uintptr:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = f(fastPtr(r, 8)) }
	case func(unsafe.Pointer) unsafe.Pointer:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = uintptr(f(fastPtr(r, 8))) }
	case func(unsafe.Pointer) int32:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = uintptr(f(fastPtr(r, 8))) }
	case func(unsafe.Pointer) bool:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = fastBool(f(fastPtr(r, 8))) }
	case func(unsafe.Pointer, unsafe.Pointer):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(fastPtr(r, 8), fastPtr(r, 9)) }
	case func(unsafe.Pointer, unsafe.Pointer) int32:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = uintptr(f(fastPtr(r, 8), fastPtr(r, 9))) }
	case func(unsafe.Pointer, uintptr) int32:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = uintptr(f(fastPtr(r, 8), r[9])) }
	case func(unsafe.Pointer, unsafe.Pointer, unsafe.Pointer) int32:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = uintptr(f(fastPtr(r, 8), fastPtr(r, 9), fastPtr(r, 10)))
		}
	case func(int32):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(int32(r[8])) }
	case func(int32) int32:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = uintptr(f(int32(r[8]))) }
	case func(int32, unsafe.Pointer):
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); f(int32(r[8]), fastPtr(r, 9)) }
	case func(uintptr) bool:
		return func(a *callbackArgs) { r := (*fastFrame)(a.args); a.result = fastBool(f(r[8])) }
	case func(float64) float64:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = uintptr(math.Float64bits(f(math.Float64frombits(uint64(r[0])))))
		}
	case func(float64, unsafe.Pointer) float64:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = uintptr(math.Float64bits(f(math.Float64frombits(uint64(r[0])), fastPtr(r, 8))))
		}
	case func(float32) float32:
		return func(a *callbackArgs) {
			r := (*fastFrame)(a.args)
			a.result = uintptr(math.Float32bits(f(math.Float32frombits(uint32(r[0])))))
		}
	}
	return nil
}

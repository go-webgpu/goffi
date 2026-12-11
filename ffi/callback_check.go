// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux || darwin || freebsd || windows) && (amd64 || arm64) && !android && !goffi_static) || ((linux || darwin || freebsd || netbsd) && amd64)

// Built where callback.go (amd64) calls it, and where callback_check_test.go
// tests it.

package ffi

import "reflect"

// checkCallbackStructArg panics if a field of the struct argument type t, at
// any depth, has a type the dispatcher cannot fill from C words:
//
//   - interface, map, chan or func: C cannot produce a valid value. The
//     dispatcher copies raw C words into the argument, and the runtime treats
//     those words as its own data structures (a type word, a map or channel
//     header, a closure): reading them crashes. A C function pointer belongs
//     in a uintptr or unsafe.Pointer field.
//   - complex64 or complex128: C passes _Complex values in SSE registers, and
//     the dispatcher classifies struct fields as integer or float only, so
//     the value and every later argument arrived wrong.
//
// Strings and slices stay allowed. A string's header is {pointer, length},
// the shape of C views such as WGPUStringView; a slice's is three words,
// {pointer, length, capacity}. The pointer refers to C memory.
func checkCallbackStructArg(t reflect.Type) {
	bad := firstNonCField(t)
	if bad == nil {
		return
	}
	msg := "ffi: callback struct argument " + t.String() + " contains " + bad.String()
	switch bad.Kind() {
	case reflect.Complex64, reflect.Complex128:
		msg += "; complex values in callback structs are not supported"
	case reflect.Func:
		msg += "; C cannot produce a func value (use uintptr or unsafe.Pointer for a C function pointer)"
	default:
		msg += "; C cannot produce an interface, map, chan or func value"
	}
	panic(msg)
}

// firstNonCField returns the first type inside t that the dispatcher cannot
// fill from C words, or nil when there is none.
func firstNonCField(t reflect.Type) reflect.Type {
	switch t.Kind() {
	case reflect.Interface, reflect.Map, reflect.Chan, reflect.Func,
		reflect.Complex64, reflect.Complex128:
		return t
	case reflect.Array:
		if t.Len() == 0 {
			return nil // no element for C to fill
		}
		return firstNonCField(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if bad := firstNonCField(t.Field(i).Type); bad != nil {
				return bad
			}
		}
		return nil
	default:
		return nil
	}
}

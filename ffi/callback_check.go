// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import "reflect"

// checkCallbackStructArg panics unless every field of the struct argument
// type t, at any depth, is plain C data: integers, floats, bool, uintptr,
// pointers and arrays or structs of those.
//
// The dispatcher copies raw C words into the argument value, so a field the
// Go runtime interprets (string, slice, map, interface, chan, func) would
// turn arbitrary C data into a Go header: reading it crashes, and the GC may
// follow it.
func checkCallbackStructArg(t reflect.Type) {
	if bad := firstNonCField(t); bad != nil {
		panic("ffi: callback struct argument " + t.String() + " contains " + bad.String() +
			"; struct arguments may hold only integers, floats, bool, pointers and arrays or structs of those")
	}
}

// firstNonCField returns the first type inside t that cannot hold C data, or
// nil when there is none.
func firstNonCField(t reflect.Type) reflect.Type {
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Uintptr, reflect.Float32, reflect.Float64, reflect.Bool,
		reflect.Pointer, reflect.UnsafePointer:
		return nil
	case reflect.Array:
		return firstNonCField(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if bad := firstNonCField(t.Field(i).Type); bad != nil {
				return bad
			}
		}
		return nil
	default:
		return t
	}
}

// checkCallbackReturn panics when a callback returns a typed Go pointer.
//
// C keeps what a callback returns, but the Go garbage collector does not
// know that: the object can be freed and its memory reused while C still
// holds the address (cgo rejects the same thing as "result has Go pointer").
// Return unsafe.Pointer or uintptr instead, and only for memory C may keep:
// C-allocated memory, memory pinned with runtime.Pinner for as long as C
// uses it, or a handle such as runtime/cgo.Handle.
func checkCallbackReturn(t reflect.Type) {
	if t.Kind() == reflect.Pointer {
		panic("ffi: callbacks cannot return a Go pointer (" + t.String() +
			"): C would keep memory the garbage collector may free; return unsafe.Pointer or uintptr " +
			"to C memory, pinned memory (runtime.Pinner) or a handle (runtime/cgo.Handle)")
	}
}

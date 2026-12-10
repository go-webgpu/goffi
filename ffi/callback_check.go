// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import "reflect"

// checkCallbackStructArg panics if a field of the struct argument type t, at
// any depth, has a type C cannot produce a valid value of: interface, map,
// chan or func. The dispatcher copies raw C words into the argument, and the
// runtime treats those words as its own data structures (a type word, a map
// or channel header, a closure): reading them crashes.
//
// Strings and slices stay allowed: their headers are a pointer and lengths,
// and C structs of the same shape ({const char *, size_t}, as in
// WGPUStringView) map onto them; the pointer refers to C memory.
func checkCallbackStructArg(t reflect.Type) {
	if bad := firstNonCField(t); bad != nil {
		panic("ffi: callback struct argument " + t.String() + " contains " + bad.String() +
			"; C cannot produce an interface, map, chan or func value")
	}
}

// firstNonCField returns the first type inside t that C cannot produce, or
// nil when there is none.
func firstNonCField(t reflect.Type) reflect.Type {
	switch t.Kind() {
	case reflect.Interface, reflect.Map, reflect.Chan, reflect.Func:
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

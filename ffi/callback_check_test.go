// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || windows) && (amd64 || arm64) && !android && !goffi_static

package ffi

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

// Pointer returns stay allowed: goffi sees only the type, and a *T may point
// to C memory (cgo checks the value instead). docs/CALLBACK_ABI.md says what
// the pointer may refer to.
func TestNewCallback_AcceptsPointerReturns(t *testing.T) {
	type obj [8]byte
	type handle unsafe.Pointer
	for name, fn := range map[string]any{
		"*obj":           func() *obj { return nil },
		"unsafe.Pointer": func() unsafe.Pointer { return nil },
		"named pointer":  func() handle { return nil },
		"uintptr":        func() uintptr { return 0 },
	} {
		if msg := panicMessage(func() { NewCallback(fn) }); msg != "" {
			t.Errorf("NewCallback(func() %s) panicked: %s", name, msg)
		}
	}
}

func TestCheckCallbackStructArg(t *testing.T) {
	type inner struct {
		A [2]float32
		P unsafe.Pointer
	}
	ok := []any{
		struct{ X, Y int64 }{},
		struct {
			In inner
			B  bool
			Q  *int32
		}{},
		struct{ Arr [3]struct{ U uint8 } }{},
		// C {pointer, length} shapes such as WGPUStringView, and
		// {pointer, length, capacity} for a slice.
		struct{ S string }{},
		struct{ Sl []byte }{},
		struct{ Nested struct{ S string } }{},
		struct{ Arr [2]string }{},
		struct{ E [0]any }{}, // no element: nothing for C to fill
	}
	for _, v := range ok {
		typ := reflect.TypeOf(v)
		if msg := panicMessage(func() { checkCallbackStructArg(typ) }); msg != "" {
			t.Errorf("%s rejected: %s", typ, msg)
		}
	}
	bad := []any{
		struct{ I any }{},
		struct{ M map[int]int }{},
		struct{ F func() }{},
		struct{ C chan int }{},
		struct{ Nested struct{ I error } }{},
		struct{ Arr [2]func() }{},
		// C passes _Complex in SSE registers; the dispatcher read them as
		// integers.
		struct{ Z complex128 }{},
		struct{ Z complex64 }{},
	}
	for _, v := range bad {
		typ := reflect.TypeOf(v)
		msg := panicMessage(func() { checkCallbackStructArg(typ) })
		if !strings.Contains(msg, "callback struct argument") {
			t.Errorf("%s accepted (panic %q)", typ, msg)
		}
		if k := typ.Field(0).Type.Kind(); (k == reflect.Complex64 || k == reflect.Complex128) && !strings.Contains(msg, "complex") {
			t.Errorf("%s: panic %q does not name complex values", typ, msg)
		}
	}
	// A C function pointer field: the message names the field type to use.
	fnField := reflect.TypeOf(struct {
		Fn func()
		UD unsafe.Pointer
	}{})
	if msg := panicMessage(func() { checkCallbackStructArg(fnField) }); !strings.Contains(msg, "uintptr") {
		t.Errorf("func field: panic %q does not suggest uintptr", msg)
	}
}

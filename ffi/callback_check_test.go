// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || windows) && (amd64 || arm64) && !goffi_static

package ffi

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

func panicMessage(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg, _ = r.(string)
			if msg == "" {
				msg = "non-string panic"
			}
		}
	}()
	f()
	return ""
}

// A callback must not hand C a typed Go pointer: C keeps it, the GC does not
// know, and the object can be freed and reused (use-after-free).
func TestNewCallback_RejectsGoPointerReturn(t *testing.T) {
	type obj struct{ v int64 }
	msg := panicMessage(func() { NewCallback(func() *obj { return &obj{} }) })
	if !strings.Contains(msg, "cannot return a Go pointer") {
		t.Fatalf("NewCallback(func() *obj) panic = %q, want a Go-pointer rejection", msg)
	}
	// unsafe.Pointer and uintptr returns stay allowed (for C or pinned memory).
	if msg := panicMessage(func() { NewCallback(func() unsafe.Pointer { return nil }) }); msg != "" {
		t.Fatalf("NewCallback(func() unsafe.Pointer) panicked: %s", msg)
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
	}
	for _, v := range ok {
		typ := reflect.TypeOf(v)
		if msg := panicMessage(func() { checkCallbackStructArg(typ) }); msg != "" {
			t.Errorf("%s rejected: %s", typ, msg)
		}
	}
	bad := []any{
		struct{ S string }{},
		struct{ I any }{},
		struct{ M map[int]int }{},
		struct{ Sl []byte }{},
		struct{ F func() }{},
		struct{ C chan int }{},
		struct{ Nested struct{ S string } }{},
		struct{ Arr [2]string }{},
		struct{ Z complex128 }{},
	}
	for _, v := range bad {
		typ := reflect.TypeOf(v)
		if msg := panicMessage(func() { checkCallbackStructArg(typ) }); !strings.Contains(msg, "callback struct argument") {
			t.Errorf("%s accepted (panic %q)", typ, msg)
		}
	}
}

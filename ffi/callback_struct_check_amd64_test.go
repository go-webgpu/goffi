// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && amd64 && !android && !goffi_static

package ffi

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// On Unix amd64 struct arguments reach the dispatcher, which copies raw C
// words into them; NewCallback must reject fields C cannot produce.
func TestNewCallback_RejectsStructWithGoReferences(t *testing.T) {
	msg := panicMessage(func() { NewCallback(func(s struct{ Hook func() }) {}) })
	if !strings.Contains(msg, "callback struct argument") {
		t.Fatalf("NewCallback(func(struct{Hook func()})) panic = %q, want a struct-field rejection", msg)
	}
}

// A C {const char *, uint64_t} string view arrives in a struct argument
// holding a Go string of the same shape (WGPUStringView callbacks).
func TestNewCallback_StringViewStructArgument(t *testing.T) {
	requireStructLib(t)
	callIt, err := GetSymbol(structTestLib, "cb_call_string_view")
	if err != nil {
		t.Fatal(err)
	}
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	var got string
	cb := NewCallback(func(v struct{ S string }) int64 {
		got = strings.Clone(v.S) // v.S points into C memory
		return int64(len(v.S))
	})
	var r int64
	if _, err := CallFunction(&cif, callIt, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&cb)}); err != nil {
		t.Fatal(err)
	}
	if r != 5 || got != "hello" {
		t.Fatalf("callback got %q (len %d), want \"hello\" (len 5)", got, r)
	}
}

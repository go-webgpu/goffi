// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && (amd64 || arm64)

// Command linktest links goffi into a binary that also contains its own cgo
// code, so the host linker links it. CI builds it in the default, PIE,
// external-link and c-shared modes (go-webgpu/goffi#72) and runs it.
package main

import (
	"fmt"
	"os"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

func main() {
	libc := "libc.so.6"
	if isFreeBSD {
		libc = "libc.so.7"
	}
	h, err := ffi.LoadLibrary(libc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	strlen, err := ffi.GetSymbol(h, "strlen")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var cif types.CallInterface
	if err := ffi.PrepareCallInterface(&cif, types.DefaultCall, types.UInt64TypeDescriptor,
		[]*types.TypeDescriptor{types.PointerTypeDescriptor}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	s := "goffi\x00"
	p := unsafe.Pointer(unsafe.StringData(s))
	var n uint64
	if _, err := ffi.CallFunction(&cif, strlen, unsafe.Pointer(&n), []unsafe.Pointer{unsafe.Pointer(&p)}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if n != 5 || cAdd(2, 3) != 5 {
		fmt.Fprintf(os.Stderr, "strlen = %d, cAdd = %d; want 5, 5\n", n, cAdd(2, 3))
		os.Exit(1)
	}
	fmt.Println("ok: goffi and cgo in one binary")
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// Command nofakecgocheck loads libc, looks up strlen in the global scope and
// calls a function pointer that did not come from GetSymbol. Built with
// CGO_ENABLED=0 -tags nofakecgo and no other cgo runtime in the binary, all
// three must return ffi.ErrNoCgoRuntime instead of the process dying in
// runtime.cgocall. CI runs it that way.
package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// notCode stands in for a C function pointer obtained without GetSymbol. The
// check must stop the call before anything jumps to it.
var notCode [16]byte

func main() {
	name := "libc.so.6"
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/lib/libSystem.B.dylib"
	case "freebsd":
		name = "libc.so.7"
	case "netbsd":
		name = "libc.so.12"
	}
	_, loadErr := ffi.LoadLibrary(name)
	fmt.Println("LoadLibrary:", loadErr)
	_, symErr := ffi.GetSymbol(nil, "strlen")
	fmt.Println("GetSymbol:", symErr)
	var cif types.CallInterface
	callErr := ffi.PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, nil)
	if callErr == nil {
		_, callErr = ffi.CallFunction(&cif, unsafe.Pointer(&notCode), nil, nil)
	}
	fmt.Println("CallFunction:", callErr)
	for _, err := range []error{loadErr, symErr, callErr} {
		if !errors.Is(err, ffi.ErrNoCgoRuntime) {
			os.Exit(1)
		}
	}
}

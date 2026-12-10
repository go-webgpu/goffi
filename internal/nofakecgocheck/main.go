// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// Command nofakecgocheck loads libc. Built with CGO_ENABLED=0 -tags nofakecgo
// and no other cgo runtime in the binary, LoadLibrary must return an error
// instead of the process dying in runtime.cgocall. CI runs it that way.
package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/go-webgpu/goffi/ffi"
)

func main() {
	name := "libc.so.6"
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/lib/libSystem.B.dylib"
	case "freebsd":
		name = "libc.so.7"
	}
	_, err := ffi.LoadLibrary(name)
	fmt.Println("LoadLibrary:", err)
	if err == nil {
		os.Exit(1)
	}
}

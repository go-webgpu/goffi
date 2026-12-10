// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

// Command nofakecgocheck loads libc and looks up strlen in the global scope.
// Built with CGO_ENABLED=0 -tags nofakecgo and no other cgo runtime in the
// binary, both must return the nofakecgo error instead of the process dying
// in runtime.cgocall. CI runs it that way.
package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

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
	_, loadErr := ffi.LoadLibrary(name)
	fmt.Println("LoadLibrary:", loadErr)
	_, symErr := ffi.GetSymbol(nil, "strlen")
	fmt.Println("GetSymbol:", symErr)
	for _, err := range []error{loadErr, symErr} {
		if err == nil || !strings.Contains(err.Error(), "nofakecgo") {
			os.Exit(1)
		}
	}
}

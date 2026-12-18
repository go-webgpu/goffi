// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !((linux || darwin || freebsd || netbsd) && amd64)

package ffi

import "github.com/go-webgpu/goffi/types"

// NewClosure returns a C function pointer whose arguments and result are
// described by cif and that calls fn. It is implemented on Unix amd64 only;
// here it returns ErrClosureUnsupported. See the Unix amd64 documentation.
func NewClosure(cif *types.CallInterface, fn ClosureFunc) (uintptr, error) {
	return 0, ErrClosureUnsupported
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && (amd64 || arm64)

package dl

// Every Linux dl profile exposes the same loader: the dynamic-import stubs
// (default), the cgo bridge (-tags goffi_cgo_dl) and the static stubs
// (-tags goffi_static). Each profile compiles these assignments, so a
// function missing from one profile, or with another signature there, fails
// that profile's test build, and code built against one profile builds
// against the others.
var (
	_ func(path string, mode int) (uintptr, error)       = Dlopen
	_ func(handle uintptr, name string) (uintptr, error) = Dlsym
	_ func(handle uintptr) error                         = Dlclose
)

const _ = RTLD_LAZY | RTLD_NOW | RTLD_GLOBAL | RTLD_LOCAL | RTLD_DEFAULT

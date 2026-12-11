// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && (amd64 || arm64)

package syscall

// Every Linux dl profile gives the call path the errno accessor the same way (see
// internal/dl/surface_test.go): the default and goffi_cgo_dl profiles return
// its address, and goffi_static returns 0.
var _ func() uintptr = ErrnoFnAddr

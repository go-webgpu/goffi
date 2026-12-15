// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !((linux || darwin || freebsd || netbsd) && (amd64 || arm64) && !(android && amd64) && !goffi_static && !cgo && nofakecgo)

package ffi

// checkCgoRuntime reports whether runtime.cgocall can work. Here goffi links
// a cgo runtime itself (runtime/cgo or internal/fakecgo), or needs none; see
// cgoruntime_nofakecgo.go for the one build that relies on another package.
func checkCgoRuntime() error { return nil }

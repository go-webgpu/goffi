// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !cgo && (darwin || freebsd || linux || netbsd) && !android && !goffi_static

package fakecgo

// callSpillProbe calls fn the way a C caller does: with a0 and a1 in R0 and
// R1, marker in the first word of its own frame, and its SP at the call as the
// first word of the callee's argument area. It returns the marker word after
// the call and the SP it used. It exists only for the regression test in
// spillprobe_arm64_test.go. Implemented in spillprobe_arm64.s.
//
//go:nosplit
//go:norace
func callSpillProbe(fn, a0, a1, marker uintptr) (markerOut, sp uintptr)

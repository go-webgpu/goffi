// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !cgo && (darwin || freebsd || linux || netbsd) && !android && !goffi_static

#include "textflag.h"

// func callSpillProbe(fn, a0, a1, marker uintptr) (markerOut, sp uintptr)
// Test helper; see spillprobe_arm64_test.go.
//
// It stands in for a C caller of one of the trampolines in trampolines_arm64.s:
// it opens the caller's frame (a C frame starts at the caller's SP), seeds marker in its
// first word, and passes a0 and a1 in R0 and R1 exactly as the C caller does.
// It returns the word that is still at its SP after the call and that SP, so
// the test can compare the callee's argument home slots with the C frame.
// SUB is needed because the Go prologue of this function is not a C frame.
TEXT ·callSpillProbe(SB), NOSPLIT, $0-48
	MOVD fn+0(FP), R9
	MOVD a0+8(FP), R0
	MOVD a1+16(FP), R1
	MOVD marker+24(FP), R10
	SUB  $(8*2), RSP
	MOVD R10, (RSP)
	CALL R9
	MOVD (RSP), R10
	MOVD RSP, R11       // unchanged by the callee: it restores its caller's SP
	ADD  $(8*2), RSP
	MOVD R10, markerOut+32(FP)
	MOVD R11, sp+40(FP)
	RET

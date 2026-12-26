// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64

#include "textflag.h"

// stackArgsProbeRaw is the address of stackArgsProbeBody, the C-ABI probe
// below, without the Go ABI wrapper the linker would put around a Go-declared
// function. The probe must see SP exactly as at a C call.
GLOBL ·stackArgsProbeRaw(SB), NOPTR|RODATA, $8
DATA ·stackArgsProbeRaw(SB)/8, $·stackArgsProbeBody(SB)

// stackArgsProbeBody records its entry SP and the first, middle and last
// stack words. It is called as a C function: X0 = output pointer, X1 = number
// of stack words (at least 1); the words start at SP.
TEXT ·stackArgsProbeBody(SB), NOSPLIT|NOFRAME, $0-0
	MOVD RSP, R2
	MOVD R2, 0(R0)      // SP at entry
	MOVD 0(RSP), R3
	MOVD R3, 8(R0)      // first word
	LSR  $1, R1, R4
	LSL  $3, R4, R5
	ADD  R5, RSP, R6
	MOVD 0(R6), R7
	MOVD R7, 16(R0)     // middle word
	SUB  $1, R1, R9
	LSL  $3, R9, R10
	ADD  R10, RSP, R11
	MOVD 0(R11), R12
	MOVD R12, 24(R0)    // last word
	RET

// readSP returns the stack pointer (RSP) and frame pointer (R29) at entry.
TEXT ·readSP(SB), NOSPLIT, $0-16
	MOVD RSP, R2
	MOVD R29, R3
	MOVD R2, stack+0(FP)
	MOVD R3, frame+8(FP)
	RET

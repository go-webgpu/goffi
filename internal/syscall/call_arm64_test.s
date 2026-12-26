// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64 && (linux || darwin || windows || freebsd || netbsd)

#include "textflag.h"

// probeStackWordsRaw is the address of probeStackWordsBody, the C-ABI probe
// below, without the Go ABI wrapper a Go-declared function would get.
GLOBL ·probeStackWordsRaw(SB), NOPTR|RODATA, $8
DATA ·probeStackWordsRaw(SB)/8, $·probeStackWordsBody(SB)

// probeStackWordsBody records its entry SP and the first, middle and last
// stack words. It is called as a C function: X0 = output pointer, X1 = number
// of stack words (at least 1); the words start at SP.
TEXT ·probeStackWordsBody(SB), NOSPLIT|NOFRAME, $0-0
	MOVD RSP, R2
	MOVD R2, 0(R0)      // SP at entry
	CBZ  R1, probe_done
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
probe_done:
	RET

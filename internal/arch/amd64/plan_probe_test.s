// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd || windows)

#include "textflag.h"

// probe is called as a C function. It records RDI, RSI, RDX, RCX, R8, R9,
// RAX, XMM0-XMM7 and the 42 words above its return address in probeRegs,
// then returns probeRet in RAX and XMM0.
TEXT probe<>(SB), NOSPLIT|NOFRAME, $0
	MOVQ	DI, ·probeRegs+0(SB)
	MOVQ	SI, ·probeRegs+8(SB)
	MOVQ	DX, ·probeRegs+16(SB)
	MOVQ	CX, ·probeRegs+24(SB)
	MOVQ	R8, ·probeRegs+32(SB)
	MOVQ	R9, ·probeRegs+40(SB)
	MOVQ	AX, ·probeRegs+48(SB)
	MOVQ	X0, ·probeRegs+56(SB)
	MOVQ	X1, ·probeRegs+64(SB)
	MOVQ	X2, ·probeRegs+72(SB)
	MOVQ	X3, ·probeRegs+80(SB)
	MOVQ	X4, ·probeRegs+88(SB)
	MOVQ	X5, ·probeRegs+96(SB)
	MOVQ	X6, ·probeRegs+104(SB)
	MOVQ	X7, ·probeRegs+112(SB)
	// Only the stack words the call passes: reading further can run off the
	// end of the thread's stack.
	MOVQ	·probeStackWords(SB), CX
	LEAQ	8(SP), SI
	LEAQ	·probeRegs+120(SB), DI
copy:
	TESTQ	CX, CX
	JZ	copied
	MOVQ	(SI), R10
	MOVQ	R10, (DI)
	ADDQ	$8, SI
	ADDQ	$8, DI
	DECQ	CX
	JMP	copy
copied:
#ifdef GOOS_windows
	// The thread's last error, Windows' errno.
	MOVQ	0x30(GS), R10
	MOVL	·probeErrno(SB), R11
	MOVL	R11, 0x68(R10)
#endif
	MOVQ	·probeRet(SB), AX
	MOVQ	·probeRet(SB), X0
	RET

// errnoProbe stands in for __errno_location.
TEXT errnoProbe<>(SB), NOSPLIT|NOFRAME, $0
	LEAQ	·probeErrno(SB), AX
	RET

// func probeAddrs() (probe, errno uintptr)
TEXT ·probeAddrs(SB), NOSPLIT, $0-16
	LEAQ	probe<>(SB), AX
	MOVQ	AX, probe+0(FP)
	LEAQ	errnoProbe<>(SB), AX
	MOVQ	AX, errno+8(FP)
	RET

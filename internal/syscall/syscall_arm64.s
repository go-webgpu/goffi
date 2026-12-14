//go:build (linux || darwin || windows || freebsd || netbsd) && arm64

#include "textflag.h"
#include "go_asm.h"

// syscallN calls a C function with 8 integer and 8 float register arguments,
// a variable number of 8-byte stack words, and an X8 sret pointer.
// AAPCS64 calling convention (Linux, macOS, Windows, FreeBSD, NetBSD).
//
// syscallN takes a pointer to a syscallArgs (syscall_arm64.go) in R0; the
// field offsets come from go_asm.h.
//
// Stack frame, from the 16-byte aligned SP that asmcgocall calls us with:
//   a 32-byte save area holding FP (R29), LR (R30) and the args pointer,
//   then round16(nstack*8) bytes holding the stack words, stack[0] at SP.
// R29 points at the save area and is callee-saved, so the C call preserves
// it; SP is restored from it afterwards. The words are copied from the
// highest address down, so a guarded stack (Windows) is touched one page at
// a time, in order. The caller bounds nstack (arm64.maxStackBytes).
//
// syscallN must be called on the g0 stack with runtime.cgocall.
GLOBL ·syscallNABI0(SB), NOPTR|RODATA, $8
DATA ·syscallNABI0(SB)/8, $syscallN(SB)

TEXT syscallN(SB), NOSPLIT|NOFRAME, $0
	SUB  $32, RSP, RSP
	MOVD R29, 0(RSP)            // save FP
	MOVD R30, 8(RSP)            // save LR
	MOVD R0, 16(RSP)            // save args pointer
	MOVD RSP, R29               // R29 = save area, survives the C call

	// R9 = args pointer (caller-saved temporary register in AAPCS64)
	MOVD R0, R9

	// Reserve round16(nstack*8) bytes and copy the stack words there,
	// stack[0] at SP, from the last word down.
	MOVD syscallArgs_nstack(R9), R10 // R10 = nstack
	LSL  $3, R10, R11                // R11 = nstack*8
	ADD  $15, R11, R12
	AND  $~15, R12, R12              // R12 = round16(nstack*8)
	MOVD RSP, R13
	SUB  R12, R13, R13
	MOVD R13, RSP
	MOVD syscallArgs_stack(R9), R14  // R14 = &stack[0]
	ADD  R11, R14, R14               // R14 = &stack[nstack]
	ADD  R11, R13, R15               // R15 = SP + nstack*8

copy_loop:
	CBZ    R10, copy_done
	MOVD.W -8(R14), R16
	MOVD.W R16, -8(R15)
	SUB    $1, R10, R10
	B      copy_loop

copy_done:
	// Load float arguments into D0-D7
	FMOVD syscallArgs_f1(R9), F0
	FMOVD syscallArgs_f2(R9), F1
	FMOVD syscallArgs_f3(R9), F2
	FMOVD syscallArgs_f4(R9), F3
	FMOVD syscallArgs_f5(R9), F4
	FMOVD syscallArgs_f6(R9), F5
	FMOVD syscallArgs_f7(R9), F6
	FMOVD syscallArgs_f8(R9), F7

	// Load X8 for large struct return pointer (AAPCS64: X8 holds sret address)
	MOVD syscallArgs_r8(R9), R8

	// Load integer arguments into X0-X7
	MOVD syscallArgs_a1(R9), R0
	MOVD syscallArgs_a2(R9), R1
	MOVD syscallArgs_a3(R9), R2
	MOVD syscallArgs_a4(R9), R3
	MOVD syscallArgs_a5(R9), R4
	MOVD syscallArgs_a6(R9), R5
	MOVD syscallArgs_a7(R9), R6
	MOVD syscallArgs_a8(R9), R7

	// Load function pointer into R10 (IP0 is R16; R10 is a plain temporary) and call
	MOVD syscallArgs_fn(R9), R10
	BL   (R10)

	// Drop the stack words and get the args pointer back.
	MOVD R29, RSP
	MOVD 16(RSP), R9

	// Save return values
	MOVD  R0, syscallArgs_r1(R9)  // X0
	MOVD  R1, syscallArgs_r2(R9)  // X1, 9-16 byte struct returns
	FMOVD F0, syscallArgs_fr1(R9) // D0, float or HFA
	FMOVD F1, syscallArgs_fr2(R9) // D1, HFA
	FMOVD F2, syscallArgs_fr3(R9) // D2, HFA
	FMOVD F3, syscallArgs_fr4(R9) // D3, HFA

	// Errno capture (conditional): only when errnoFn is non-zero.
	// Safe window: we are still on g0, same OS thread as the C call.
	// R19 and R20 are callee-saved under AAPCS64, so they survive BL (R20).
	MOVD syscallArgs_errnoFn(R9), R20
	CBZ  R20, errno_done
	MOVD R9, R19                  // R19 = save args pointer across the errno call
	BL   (R20)                    // __errno_location()/__error() → R0 = &errno (int*)
	MOVW (R0), R0                 // R0 = *(&errno) as uint32, zero-extended to 64 bits
	MOVD R0, syscallArgs_errno(R19)

errno_done:
	// Restore frame and return
	MOVD 8(RSP), R30              // restore LR
	MOVD 0(RSP), R29              // restore FP
	ADD  $32, RSP, RSP
	MOVD $0, R0                   // no error (ignored by runtime.cgocall)
	RET

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2022 The Ebitengine Authors
// SPDX-FileCopyrightText: 2025-2026 Andrey Kolkov and GoGPU Contributors

//go:build !cgo && (darwin || freebsd || linux || netbsd) && !goffi_static

#include "textflag.h"
#include "go_asm.h"
#include "abi_arm64.h"

// These trampolines map the gcc ABI to Go ABIInternal and then calls into the Go equivalent functions.
// Note that C arguments are passed in R0-R7, which matches Go ABIInternal for the first eight arguments.
// R9 is used as a temporary register.
//
// The Go ABI requires a caller to reserve stack spill space for every
// register-based argument of an ABIInternal callee (abi-internal.md, "Function
// call argument and result passing"); the callee stores a register argument
// there when it is unoptimized or takes the argument's address. On arm64 the
// first slot is at entrySP+8, where entrySP is the caller's SP at the CALL
// (abi-internal.md, "arm64 architecture", stack layout), so each trampoline
// below declares a frame of 8 bytes per register argument of its callee. The
// assembler opens the declared frame plus the 16 bytes that hold the saved R30
// and R29, rounded up to a multiple of 16 (a declared $8 or $16 frame becomes
// 32 at the call, a declared $32 becomes 48), and keeps RSP 16-byte aligned
// (cmd/internal/obj/arm64/obj7.go). Without that frame the register
// arguments' home slots reach the first words of the C caller's frame, which
// is live C state (TASK-110).

// x_cgo_init(g *G, setg uintptr) takes two integer arguments in R0 and R1 on
// the Unix targets, but four on Android (g, setg, &runtime.tls_g, TLS base;
// go_android_arm64.go), and this file also builds for android through the
// linux tag. Reserve four spill slots unconditionally: the extra 16 bytes are
// harmless on the two-argument targets. With the declared $32 frame the
// effective frame is 48 bytes, so the fourth home slot (entrySP+32) stays
// below the C caller's SP.
TEXT x_cgo_init_trampoline(SB), NOSPLIT, $32-0
	MOVD ·x_cgo_init_call(SB), R9
	MOVD (R9), R9
	CALL R9
	RET

// x_cgo_thread_start(arg *ThreadStart) takes one integer argument in R0:
// reserve one spill slot. With a $0 frame the slot would fall in the unused
// top word of the 16-byte prologue, so the reservation would depend on the
// prologue's size and not on the ABI.
TEXT x_cgo_thread_start_trampoline(SB), NOSPLIT, $8-0
	MOVD ·x_cgo_thread_start_call(SB), R9
	MOVD (R9), R9
	CALL R9
	RET

// x_cgo_setenv(arg *[2]*byte) takes one integer argument in R0: one spill
// slot, reserved by the frame for the same reason as x_cgo_thread_start.
TEXT x_cgo_setenv_trampoline(SB), NOSPLIT, $8-0
	MOVD ·x_cgo_setenv_call(SB), R9
	MOVD (R9), R9
	CALL R9
	RET

// x_cgo_unsetenv(arg *[1]*byte) takes one integer argument in R0: one spill
// slot, reserved by the frame for the same reason as x_cgo_thread_start.
TEXT x_cgo_unsetenv_trampoline(SB), NOSPLIT, $8-0
	MOVD ·x_cgo_unsetenv_call(SB), R9
	MOVD (R9), R9
	CALL R9
	RET

TEXT x_cgo_notify_runtime_init_done_trampoline(SB), NOSPLIT, $0-0
	CALL ·x_cgo_notify_runtime_init_done(SB)
	RET

TEXT x_cgo_bindm_trampoline(SB), NOSPLIT, $0
	CALL ·x_cgo_bindm(SB)
	RET

// func setg_trampoline(setg uintptr, g uintptr)
//
// The callee is a C-ABI function pointer, runtime's setg_gcc
// (src/runtime/asm_arm64.s): C code calls it directly (runtime/cgo
// crosscall1), and it consumes g in R0 without spilling it. The Go caller-side
// spill space for ABIInternal callees therefore does not apply here; the 16
// bytes declared below are ABI0 arguments, not an outgoing argument area.
TEXT ·setg_trampoline(SB), NOSPLIT, $0-16
	MOVD G+8(FP), R0
	MOVD setg+0(FP), R9
	CALL R9
	RET

// Unlike crosscall2 this function is not NOFRAME: the assembler's prologue
// already saves R30 and stores the caller's R29 at -8(RSP), which the manual
// SUB below moves to 8*23(RSP). Saving R29/R30 by hand at 8*22 overwrote that
// slot with R30, so the epilogue returned to C with R29 = R30 and glibc's
// start_thread faulted when the thread exited (linux/arm64).
TEXT threadentry_trampoline(SB), NOSPLIT, $0-0
	// See crosscall2.
	SUB  $(8*24), RSP
	STP  (R0, R1), (8*1)(RSP)
	MOVD R3, (8*3)(RSP)

	SAVE_R19_TO_R28(8*4)
	SAVE_F8_TO_F15(8*14)

	MOVD ·threadentry_call(SB), R9
	MOVD (R9), R9
	CALL R9
	MOVD $0, R0                    // TODO: get the return value from threadentry

	RESTORE_R19_TO_R28(8*4)
	RESTORE_F8_TO_F15(8*14)

	ADD $(8*24), RSP
	RET

TEXT ·call5(SB), NOSPLIT, $0-0
	MOVD fn+0(FP), R9
	MOVD a1+8(FP), R0
	MOVD a2+16(FP), R1
	MOVD a3+24(FP), R2
	MOVD a4+32(FP), R3
	MOVD a5+40(FP), R4
	CALL R9
	MOVD R0, ret+48(FP)
	RET

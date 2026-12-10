// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && arm64 && !goffi_static

#include "textflag.h"

// Jump through the addresses internal/cdl resolved with cgo; see
// dl_elf_cgo.go. R16 (IP0) is the AAPCS64 intra-procedure-call scratch
// register, free to clobber on the way into a C function.

TEXT dlopen_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVD ·goffiDlopenAddr(SB), R16
	JMP  (R16)

TEXT dlsym_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVD ·goffiDlsymAddr(SB), R16
	JMP  (R16)

TEXT dlerror_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVD ·goffiDlerrorAddr(SB), R16
	JMP  (R16)

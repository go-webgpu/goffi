// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && amd64 && !goffi_static

#include "textflag.h"

// Jump through the addresses internal/cdl resolved with cgo; see
// dl_elf_cgo.go. R11 is caller-saved scratch in the System V ABI.

TEXT dlopen_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ ·goffiDlopenAddr(SB), R11
	JMP  R11

TEXT dlsym_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ ·goffiDlsymAddr(SB), R11
	JMP  R11

TEXT dlerror_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ ·goffiDlerrorAddr(SB), R11
	JMP  R11

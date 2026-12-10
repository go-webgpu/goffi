// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && amd64 && !goffi_static

#include "textflag.h"

// goffi_errno_location_stub jumps to __errno_location (glibc, musl) or
// __error (FreeBSD) through the address internal/cdl resolved with cgo.
TEXT goffi_errno_location_stub(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ ·goffiErrnoAddr(SB), R11
	JMP  R11

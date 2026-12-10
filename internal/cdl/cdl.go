// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && !goffi_static

// Package cdl gives the addresses of dlopen, dlsym, dlerror and the errno
// function through real cgo, for ELF builds with CGO_ENABLED=1.
//
// Under CGO_ENABLED=0 goffi names these functions with
// //go:cgo_import_dynamic and its assembly stubs jump straight to them; Go's
// internal linker turns those jumps into PLT calls. A binary linked by the
// host linker (any other package with import "C", -linkmode=external,
// -buildmode=c-shared or c-archive) cannot carry such a relocation against an
// SDYNIMPORT symbol and failed to link (go-webgpu/goffi#72). With cgo
// enabled the stubs load these addresses instead, which the host linker
// resolves like any C function pointer. purego takes the same approach.
//
// The package is separate because Go assembly cannot live in a package that
// uses import "C".
package cdl

/*
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#ifdef __FreeBSD__
extern int *__error(void);
static void *goffi_errno_fn(void) { return (void *)__error; }
#else
extern int *__errno_location(void);
static void *goffi_errno_fn(void) { return (void *)__errno_location; }
#endif
*/
import "C"

import "unsafe"

// Addresses of the C functions goffi's assembly stubs jump to.
var (
	Dlopen  = uintptr(unsafe.Pointer(C.dlopen))
	Dlsym   = uintptr(unsafe.Pointer(C.dlsym))
	Dlerror = uintptr(unsafe.Pointer(C.dlerror))
	Errno   = uintptr(C.goffi_errno_fn())
)

// Copyright 2010 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build netbsd && !cgo && !goffi_static

package fakecgo

import _ "unsafe" // for go:linkname

// Supply environ, __progname and __ps_strings, because we don't
// link against the standard NetBSD crt0.o and the
// libc dynamic library needs them. Same shape as Go's own
// runtime/cgo/netbsd.go and purego's internal/fakecgo/netbsd.go, which runs a
// full test suite on NetBSD in a VM without promoting these to the dynamic
// symbol table — so unlike freebsd.go this file needs no
// //go:cgo_export_dynamic and no fakecgo=-std build flag.

//go:linkname _environ environ
//go:linkname _progname __progname
//go:linkname ___ps_strings __ps_strings

var (
	_environ      uintptr
	_progname     uintptr
	___ps_strings uintptr
)

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build freebsd && !cgo && !goffi_static

package dl

// Under CGO_ENABLED=0 the assembly stubs jump to these dynamically imported
// symbols, which Go's internal linker resolves. With CGO_ENABLED=1 the host
// linker links the binary and cannot relocate against them, so dl_elf_cgo.go
// supplies the addresses through internal/cdl instead.

//go:cgo_import_dynamic goffi_dlopen dlopen "libc.so.7"
//go:cgo_import_dynamic goffi_dlsym dlsym "libc.so.7"
//go:cgo_import_dynamic goffi_dlerror dlerror "libc.so.7"
//go:cgo_import_dynamic goffi_dlclose dlclose "libc.so.7"
//go:cgo_import_dynamic _ _ "libc.so.7"

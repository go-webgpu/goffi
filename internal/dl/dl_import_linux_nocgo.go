// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && !cgo && !goffi_static

package dl

// Under CGO_ENABLED=0 the assembly stubs jump to these dynamically imported
// symbols, which Go's internal linker resolves. With CGO_ENABLED=1 the host
// linker links the binary and cannot relocate against them, so dl_elf_cgo.go
// supplies the addresses through internal/cdl instead.

//go:cgo_import_dynamic goffi_dlopen dlopen "libdl.so.2"
//go:cgo_import_dynamic goffi_dlsym dlsym "libdl.so.2"
//go:cgo_import_dynamic goffi_dlerror dlerror "libdl.so.2"
//go:cgo_import_dynamic goffi_dlclose dlclose "libdl.so.2"
//go:cgo_import_dynamic _ _ "libdl.so.2"

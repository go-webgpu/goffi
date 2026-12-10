// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && !goffi_static

package dl

import "github.com/go-webgpu/goffi/internal/cdl"

// Read by dl_stubs_elf_cgo_{amd64,arm64}.s. See package cdl for why ELF cgo
// builds do not use //go:cgo_import_dynamic.
var (
	goffiDlopenAddr  = cdl.Dlopen
	goffiDlsymAddr   = cdl.Dlsym
	goffiDlerrorAddr = cdl.Dlerror
)

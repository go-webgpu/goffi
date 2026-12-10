// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || freebsd) && cgo && (amd64 || arm64) && !goffi_static

package syscall

import "github.com/go-webgpu/goffi/internal/cdl"

// Read by errno_stubs_elf_cgo_{amd64,arm64}.s. See package cdl for why ELF
// cgo builds do not use //go:cgo_import_dynamic.
var goffiErrnoAddr = cdl.Errno //nolint:unused // read by errno_stubs_elf_cgo_*.s

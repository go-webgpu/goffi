// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_static && goffi_cgo_dl

package dl

// goffi_static removes dynamic loading, and goffi_cgo_dl loads libraries
// through cgo: the two profiles exclude each other. A build with both fails
// here, naming the conflict, rather than letting one tag win silently.
var _ = goffi_static_and_goffi_cgo_dl_cannot_be_combined

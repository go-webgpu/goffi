// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64 && !cgo && !windows

package syscall

// With CGO_ENABLED=0 the runtime.cgocall machinery used by the arm64 call
// trampoline is supplied by internal/fakecgo. With CGO_ENABLED=1,
// internal/syscall/cgo.go links runtime/cgo instead, and on Windows
// runtime.cgocall works without fakecgo, so the import is excluded there.
import _ "github.com/go-webgpu/goffi/internal/fakecgo"

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !windows && !((amd64 || arm64) && (linux || darwin || freebsd) && !(android && amd64))

package syscall

// ErrnoFnAddr returns 0: goffi has no call path on this platform (see
// ffi/platform_other.go), so there is no errno to capture.
func ErrnoFnAddr() uintptr { return 0 }

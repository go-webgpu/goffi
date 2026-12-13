// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !windows && !((amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64))

// The supported set, which this file's constraint negates, is
// (amd64 || arm64) && (linux || darwin || freebsd || netbsd) && !(android && amd64),
// plus windows. Keep it in step, when a platform is added, with the files
// that test it: ffi/platform_other.go, ffi/platform_other_test.go,
// ffi/cname.go, ffi/init_amd64.go, ffi/init_arm64.go, ffi/callback.go,
// ffi/callback_amd64.s, ffi/fakecgo_unix.go, ffi/fakecgo_static.go and
// internal/syscall/errno_{other,unix,static,android_cgo}.go.

package syscall

// ErrnoFnAddr returns 0: goffi has no call path on this platform (see
// ffi/platform_other.go), so there is no errno to capture.
func ErrnoFnAddr() uintptr { return 0 }

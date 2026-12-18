// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && amd64

package ffi

// callbackIsFast reports whether the callback at trampoline address ptr was
// registered with a fast path.
func callbackIsFast(ptr uintptr) bool {
	return callbacks.entries[callbackIndex(ptr)].Load().fast != nil
}

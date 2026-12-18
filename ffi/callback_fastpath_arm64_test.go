// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd) && arm64

package ffi

// callbackIsFast reports whether the callback at trampoline address ptr was
// registered with a fast path.
func callbackIsFast(ptr uintptr) bool {
	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()
	return callbacks.fast[callbackIndex(ptr)] != nil
}

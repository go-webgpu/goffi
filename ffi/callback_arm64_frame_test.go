// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && arm64

package ffi

import (
	"testing"
	"unsafe"
)

// The dispatcher (callback_arm64.s) builds callbackArgs at
// RSP+sizeof(callbackArgs) in a 288-byte frame whose top 128 bytes, from
// RSP+160, hold the saved argument registers. A larger callbackArgs would
// overwrite D0-D7 before callbackWrap reads them.
func TestCallbackArgsFitDispatcherFrame(t *testing.T) {
	if end := 2 * unsafe.Sizeof(callbackArgs{}); end > 160 {
		t.Fatalf("callbackArgs ends at RSP+%d, past the saved registers at RSP+160: grow the frame in callback_arm64.s", end)
	}
}

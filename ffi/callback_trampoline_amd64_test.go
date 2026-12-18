// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && amd64

package ffi

import (
	"encoding/binary"
	"testing"
	"unsafe"
)

//go:linkname _callbackDispatcher github.com/go-webgpu/goffi/ffi.callbackDispatcher
var _callbackDispatcher byte

// Every one of the maxCallbacks trampoline entries loads its own index into
// R11 and jumps to callbackDispatcher, 16 bytes apart (callback_amd64.s).
// A table edit that skipped, repeated or resized an entry would send a
// callback to another slot's function.
func TestTrampolineTable_EveryEntry(t *testing.T) {
	dispatcher := uintptr(unsafe.Pointer(&_callbackDispatcher))
	for i := range maxCallbacks {
		addr := trampolineEntryAddr(i)
		entry := unsafe.Add(unsafe.Pointer(&_callbackTrampoline), addr-trampolineBaseAddr)
		code := unsafe.Slice((*byte)(entry), 11)
		// 41 BB imm32: MOVL $imm32, R11. E9 rel32: JMP rel32.
		if code[0] != 0x41 || code[1] != 0xBB || code[6] != 0xE9 {
			t.Fatalf("entry %d at %#x: % x, want MOVL $%d, R11; JMP", i, addr, code, i)
		}
		if idx := binary.LittleEndian.Uint32(code[2:6]); idx != uint32(i) {
			t.Fatalf("entry %d loads index %d", i, idx)
		}
		rel := int32(binary.LittleEndian.Uint32(code[7:11]))
		if target := addr + 11 + uintptr(rel); target != dispatcher {
			t.Fatalf("entry %d jumps to %#x, want callbackDispatcher at %#x", i, target, dispatcher)
		}
	}
}

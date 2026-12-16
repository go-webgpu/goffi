// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit

package jit

import (
	"encoding/binary"
	"testing"
)

// Preparing a new signature after each call maps a page per signature;
// past maxMapped, Install refuses and the caller keeps its generic path.
func TestMappedCap(t *testing.T) {
	if !enabled {
		t.Skip("no bridges here")
	}
	before := mapped
	t.Cleanup(func() {
		mu.Lock()
		current, installs, mapped = nil, map[string]*Code{}, before
		mu.Unlock()
	})
	installed := 0
	for i := range maxMapped {
		code := binary.LittleEndian.AppendUint32(append([]byte(nil), testCode...), uint32(i))
		c := Install(code)
		if c == nil {
			break
		}
		installed++
		c.chunk.state.Store(sealed) // as if called through, without making it executable
	}
	// The pages are left mapped; the cleanup only lets later tests map more.
	if mapped > maxMapped || mapped+16<<10 < maxMapped {
		t.Errorf("mapped %d bytes, cap %d", mapped, maxMapped)
	}
	if installed == 0 || installed > maxMapped/4096 {
		t.Errorf("%d bridges installed under the cap", installed)
	}
}

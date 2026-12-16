// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit

package jit

import (
	"errors"
	"testing"
)

// testCode passes validCode; it is never run.
var testCode = []byte{0xc3}

// When the platform refuses to make a chunk executable, the call through it
// reports false without running, so the caller takes its generic path, and
// no bridges are installed afterwards.
func TestSealRefused(t *testing.T) {
	if !enabled {
		t.Skip("no bridges here")
	}
	t.Cleanup(func() {
		mu.Lock()
		sealChunk, enabled, current, installs = sealExec, true, nil, map[string]*Code{}
		mu.Unlock()
	})
	mu.Lock()
	sealChunk = func(*chunk) error { return errors.New("refused") }
	current = nil
	mu.Unlock()

	c := Install(testCode)
	if c == nil {
		t.Fatal("not installed")
	}
	if _, ok := Call(c, nil, nil, nil, 0); ok {
		t.Fatal("Call ran a bridge whose chunk is not executable")
	}
	if c.chunk.state.Load() != failed {
		t.Fatalf("chunk state %d, want failed", c.chunk.state.Load())
	}
	if Install(append(testCode, 0)) != nil {
		t.Fatal("a bridge was installed after a refused seal")
	}
}

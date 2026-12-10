// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && amd64 && !goffi_static

package ffi

import (
	"strings"
	"testing"
)

// On Unix amd64 struct arguments reach the dispatcher, which copies raw C
// words into them; NewCallback must reject fields Go would interpret.
func TestNewCallback_RejectsStructWithGoReferences(t *testing.T) {
	msg := panicMessage(func() { NewCallback(func(s struct{ Name string }) {}) })
	if !strings.Contains(msg, "callback struct argument") {
		t.Fatalf("NewCallback(func(struct{Name string})) panic = %q, want a struct-field rejection", msg)
	}
}

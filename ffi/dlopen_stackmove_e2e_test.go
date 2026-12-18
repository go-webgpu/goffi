// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd) && !android && (amd64 || arm64) && !goffi_static

package ffi

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

//go:noinline
func growGoroutineStack(n int) int {
	var buf [1024]byte
	buf[n%len(buf)] = byte(n)
	if n == 0 {
		return int(buf[0])
	}
	return growGoroutineStack(n-1) + int(buf[n%len(buf)])
}

// TestLoadLibrary_ConstructorCallbackMovesStack loads a library whose
// constructor calls a goffi callback that grows (and so moves) the goroutine
// stack while dlopen is still running. dlopen then writes the handle through
// the pointer to its argument block; that block must not be on the moved stack.
func TestLoadLibrary_ConstructorCallbackMovesStack(t *testing.T) {
	if structTestLibSkip != "" {
		t.Skip(structTestLibSkip)
	}
	cc := os.Getenv("CC")
	if cc == "" {
		cc = "gcc"
	}
	ccPath, err := exec.LookPath(cc)
	if err != nil {
		t.Skipf("no C compiler: %v", err)
	}
	soPath := filepath.Join(t.TempDir(), "libctorhook.so")
	cmd := exec.Command(ccPath, "-shared", "-fPIC", "-O2", "-o", soPath, filepath.Join("testdata", "ctorhook.c"))
	cmd.Stderr = os.Stderr
	if runErr := cmd.Run(); runErr != nil {
		t.Fatalf("build ctorhook: %v", runErr)
	}

	hookVar, err := GetSymbol(structTestLib, "goffi_ctor_hook")
	if err != nil {
		t.Fatal(err)
	}
	called := 0
	cb := NewCallback(func() {
		called++
		growGoroutineStack(2000) // about 2 MB: the stack must move
	})
	*(*uintptr)(hookVar) = cb
	defer func() { *(*uintptr)(hookVar) = 0 }()

	done := make(chan error, 1)
	go func() { // a fresh goroutine starts with a small stack
		lib, err := LoadLibrary(soPath)
		if err == nil {
			_, err = GetSymbol(lib, "ctorhook_marker")
		}
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatalf("LoadLibrary after the constructor moved the stack: %v", err)
	}
	if called != 1 {
		t.Fatalf("constructor callback ran %d times, want 1", called)
	}
}

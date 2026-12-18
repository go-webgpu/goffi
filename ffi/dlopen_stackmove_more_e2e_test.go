// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && (amd64 || arm64) && !goffi_static

package ffi

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"
)

// buildHookLib compiles testdata/<src> into a shared library.
func buildHookLib(t *testing.T, src string) string {
	t.Helper()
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
	so := filepath.Join(t.TempDir(), "lib"+strings.TrimSuffix(src, ".c")+".so")
	cmd := exec.Command(ccPath, "-shared", "-fPIC", "-O2", "-o", so, filepath.Join("testdata", src))
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build %s: %v", src, err)
	}
	return so
}

// copyLibrary copies a library to a new path, so that dlopen treats it as a
// new object and runs its constructor again.
func copyLibrary(t *testing.T, src string, i int) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), fmt.Sprintf("libcopy%d.so", i))
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

// setCtorHook stores a goffi callback of fn in goffi_ctor_hook, which the
// test libraries' constructors and ifunc resolvers call, and clears it when
// the test ends.
func setCtorHook(t *testing.T, fn func()) {
	t.Helper()
	hookVar, err := GetSymbol(structTestLib, "goffi_ctor_hook")
	if err != nil {
		t.Fatal(err)
	}
	*(*uintptr)(hookVar) = NewCallback(fn)
	t.Cleanup(func() { *(*uintptr)(hookVar) = 0 })
}

// onFreshGoroutine runs fn on a new goroutine (small stack).
func onFreshGoroutine(fn func() error) error {
	done := make(chan error, 1)
	go func() { done <- fn() }()
	return <-done
}

// A constructor that grows the stack by more than 100 MB.
func TestLoadLibrary_ConstructorGrowsStackMassively(t *testing.T) {
	so := buildHookLib(t, "ctorhook.c")
	var called atomic.Int32
	setCtorHook(t, func() {
		called.Add(1)
		growGoroutineStack(100000)
		runtime.GC()
	})
	err := onFreshGoroutine(func() error {
		lib, err := LoadLibrary(so)
		if err != nil {
			return err
		}
		if lib == nil {
			return fmt.Errorf("nil handle without error")
		}
		_, err = GetSymbol(lib, "ctorhook_marker")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if called.Load() != 1 {
		t.Fatalf("constructor ran %d times", called.Load())
	}
}

// The constructor callback itself fails a LoadLibrary and a GetSymbol, loads
// a second copy (nested constructor), then moves the stack. After the outer
// dlopen returns, the failure paths (dlerror) are exercised on the moved stack.
func TestLoadLibrary_NestedAndFailurePathsAfterStackMove(t *testing.T) {
	so := buildHookLib(t, "ctorhook.c")
	inner := copyLibrary(t, so, 1)
	var depth, called atomic.Int32
	var cbErr atomic.Value
	fail := func(format string, a ...any) { cbErr.CompareAndSwap(nil, fmt.Sprintf(format, a...)) }
	checkFailures := func(where string) {
		_, err := LoadLibrary("/nonexistent/libhook_nope.so")
		if err == nil || !strings.Contains(err.Error(), "libhook_nope.so") || strings.Contains(err.Error(), "unknown error") {
			fail("%s: dlopen of a missing library: %v", where, err)
		}
		_, err = GetSymbol(structTestLib, "hook_no_such_symbol")
		if err == nil || !strings.Contains(err.Error(), "hook_no_such_symbol") || strings.Contains(err.Error(), "unknown error") {
			fail("%s: dlsym of a missing symbol: %v", where, err)
		}
	}
	setCtorHook(t, func() {
		called.Add(1)
		checkFailures("in callback, before the move")
		if depth.Add(1) == 1 {
			lib, err := LoadLibrary(inner)
			if err != nil || lib == nil {
				fail("nested LoadLibrary: %v", err)
			} else if _, err := GetSymbol(lib, "ctorhook_marker"); err != nil {
				fail("nested GetSymbol: %v", err)
			}
		}
		growGoroutineStack(3000)
		checkFailures("in callback, after the move")
	})
	err := onFreshGoroutine(func() error {
		lib, err := LoadLibrary(so)
		if err != nil {
			return err
		}
		checkFailures("after the outer dlopen")
		// Loading the same path again runs no constructor and gives the same handle.
		again, err := LoadLibrary(so)
		if err != nil || again != lib {
			return fmt.Errorf("reload: handle %p vs %p, err %v", again, lib, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg := cbErr.Load(); msg != nil {
		t.Fatal(msg)
	}
	if called.Load() != 2 {
		t.Fatalf("constructors ran %d times, want 2", called.Load())
	}
}

// Many goroutines load distinct copies at once; every constructor callback
// moves its goroutine's stack while others allocate and collect.
func TestLoadLibrary_ConcurrentConstructorsMoveStacks(t *testing.T) {
	so := buildHookLib(t, "ctorhook.c")
	const n = 48
	paths := make([]string, n)
	for i := range paths {
		paths[i] = copyLibrary(t, so, i)
	}
	var called atomic.Int32
	setCtorHook(t, func() {
		c := called.Add(1)
		growGoroutineStack(500 + int(c)*40)
		if c%8 == 0 {
			runtime.GC()
		}
	})
	stop := make(chan struct{})
	var churn sync.WaitGroup
	for i := 0; i < 4; i++ {
		churn.Add(1)
		go func() {
			defer churn.Done()
			var keep [][]byte
			for {
				select {
				case <-stop:
					return
				default:
				}
				keep = append(keep, make([]byte, 40)) // same size class as the argument blocks
				if len(keep) > 4096 {
					keep = nil
				}
				if _, err := LoadLibrary("/nonexistent/libhook_churn.so"); err == nil ||
					!strings.Contains(err.Error(), "libhook_churn.so") {
					panic(fmt.Sprintf("missing library error: %v", err))
				}
			}
		}()
	}
	handles := make([]unsafe.Pointer, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lib, err := LoadLibrary(paths[i])
			if err == nil {
				var sym unsafe.Pointer
				sym, err = GetSymbol(lib, "ctorhook_marker")
				if err == nil && sym == nil {
					err = fmt.Errorf("nil symbol")
				}
			}
			handles[i], errs[i] = lib, err
		}()
	}
	wg.Wait()
	close(stop)
	churn.Wait()
	seen := map[unsafe.Pointer]int{}
	for i := range handles {
		if errs[i] != nil {
			t.Errorf("goroutine %d: %v", i, errs[i])
			continue
		}
		if j, dup := seen[handles[i]]; dup {
			t.Errorf("goroutines %d and %d got the same handle %p", i, j, handles[i])
		}
		seen[handles[i]] = i
	}
	if called.Load() != n {
		t.Errorf("constructors ran %d times, want %d", called.Load(), n)
	}
}

// dlsym() of a GNU indirect function runs the resolver, which calls back into
// Go and moves the stack while dlsym is running. This checks the dlsym
// argument block, as the tests above check dlopen's.
func TestGetSymbol_IfuncResolverMovesStack(t *testing.T) {
	so := buildHookLib(t, "ifunchook.c")
	var called atomic.Int32
	setCtorHook(t, func() {
		called.Add(1)
		growGoroutineStack(2000)
	})
	err := onFreshGoroutine(func() error {
		lib, err := LoadLibrary(so)
		if err != nil {
			return err
		}
		before := called.Load()
		sym, err := GetSymbol(lib, "ifunc_marker")
		if err != nil {
			return fmt.Errorf("GetSymbol (resolver ran %d times): %w", called.Load()-before, err)
		}
		if sym == nil {
			return fmt.Errorf("nil symbol")
		}
		if called.Load() == before {
			return fmt.Errorf("resolver did not run during dlsym; the test proves nothing")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build (linux || darwin || freebsd || netbsd) && amd64

package ffi

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestStackArgumentsRefillOnlyThePool checks that a call passing arguments on
// the stack allocates nothing of its own, in steady state and after a
// collection has emptied the pool of argument blocks. Refilling the pool
// allocates the block inside sync.Pool; the stack words must not cost an
// allocation outside it.
func TestStackArgumentsRefillOnlyThePool(t *testing.T) {
	handle, err := LoadLibrary(systemLibC(t))
	if err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	defer FreeLibrary(handle)

	// getnameinfo(sa, salen, host, hostlen, serv, servlen, flags) takes seven
	// integer arguments, so flags goes on the stack. 127.0.0.1 named with
	// NI_NUMERICHOST is formatted without a lookup, so the host reads back
	// only if flags arrived.
	fn, err := GetSymbol(handle, "getnameinfo")
	if err != nil {
		t.Fatalf("GetSymbol(getnameinfo): %v", err)
	}
	cif := &types.CallInterface{}
	if err := PrepareCallInterface(cif, systemConvention(), types.SInt32TypeDescriptor,
		[]*types.TypeDescriptor{
			types.PointerTypeDescriptor, types.UInt32TypeDescriptor,
			types.PointerTypeDescriptor, types.UInt32TypeDescriptor,
			types.PointerTypeDescriptor, types.UInt32TypeDescriptor,
			types.SInt32TypeDescriptor,
		}); err != nil {
		t.Fatalf("PrepareCallInterface: %v", err)
	}
	sa := [16]byte{0: 2, 4: 127, 7: 1}
	flags := int32(1)
	if runtime.GOOS != "linux" {
		sa[0], sa[1] = 16, 2
		flags = 2
	}
	psa := unsafe.Pointer(&sa[0])
	var name [64]byte
	host := unsafe.Pointer(&name[0])
	salen, hostlen, servlen := uint32(len(sa)), uint32(len(name)), uint32(0)
	var serv unsafe.Pointer
	avalue := []unsafe.Pointer{
		unsafe.Pointer(&psa), unsafe.Pointer(&salen),
		unsafe.Pointer(&host), unsafe.Pointer(&hostlen),
		unsafe.Pointer(&serv), unsafe.Pointer(&servlen),
		unsafe.Pointer(&flags),
	}
	var result int32
	call := func() {
		if _, err := CallFunction(cif, fn, unsafe.Pointer(&result), avalue); err != nil {
			t.Fatalf("getnameinfo: %v", err)
		}
	}
	call()
	if result != 0 || string(name[:10]) != "127.0.0.1\x00" {
		t.Fatalf("getnameinfo(127.0.0.1, NI_NUMERICHOST) = %d, %q, so this is measuring a call that does not work", result, name[:10])
	}

	if n := testing.AllocsPerRun(100, call); n != 0 {
		t.Errorf("%v allocations per call in steady state, want 0", n)
	}

	// The profile's collections empty the pool, so each round's first call
	// refills it.
	if sites := refillAllocs(20, call); len(sites) != 0 {
		for site, n := range sites {
			t.Errorf("%d allocations in 20 refilling calls at %s, outside the pool", n, site)
		}
	}
}

// refillAllocs makes n calls, each after the collections that empty the
// argument-block pool, with every allocation profiled, and counts by the
// function that made them the allocations under CallFunction that are not the
// pool's own.
func refillAllocs(n int, call func()) map[string]int64 {
	was := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = was }()
	before := memRecords()
	for range n {
		runtime.GC()
		runtime.GC()
		call()
	}
	after := memRecords()
	sites := map[string]int64{}
	for k, c := range after {
		if c -= before[k]; c <= 0 {
			continue
		}
		frames := runtime.CallersFrames(k[:])
		site, under, pool := "", false, false
		for {
			fr, more := frames.Next()
			if site == "" && !strings.HasPrefix(fr.Function, "runtime.") {
				site = fr.Function
			}
			under = under || fr.Function == "github.com/go-webgpu/goffi/ffi.CallFunction"
			pool = pool || strings.HasPrefix(fr.Function, "sync.(*Pool).")
			if !more {
				break
			}
		}
		if under && !pool {
			sites[site] += c
		}
	}
	return sites
}

// memRecords is the allocation profile by stack. The profile can be two
// collections behind, so it collects three times first.
func memRecords() map[[32]uintptr]int64 {
	for range 3 {
		runtime.GC()
	}
	n, _ := runtime.MemProfile(nil, true)
	for {
		rs := make([]runtime.MemProfileRecord, n+64)
		var ok bool
		if n, ok = runtime.MemProfile(rs, true); ok {
			m := make(map[[32]uintptr]int64, n)
			for _, r := range rs[:n] {
				m[r.Stack0] += r.AllocObjects
			}
			return m
		}
	}
}

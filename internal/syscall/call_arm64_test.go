// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64 && (linux || darwin || windows || freebsd || netbsd)

package syscall

import (
	"runtime"
	"testing"
	"unsafe"
)

// probeWordsResult is what probeStackWords records from the C-ABI side.
type probeWordsResult struct {
	SP    uintptr
	First uintptr
	Mid   uintptr
	Last  uintptr
}

// probeWordsSink keeps probe results on the heap. The probe writes through a
// pointer passed as a uintptr, which the runtime does not track: a result on
// the goroutine stack would be copied away by a stack move while the call
// runs (growth at CallNFloatErrno's prologue, as under -race), leaving the
// probe writing to the old copy. Assigned by callProbeStack and the
// allocation test.
var probeWordsSink *probeWordsResult

// probeStackWordsRaw is the raw C-ABI address of the probe in
// call_arm64_test.s (no Go ABI wrapper): X0 is the output pointer, X1 the
// number of stack words, and the words start at SP.
var probeStackWordsRaw uintptr

// callProbeStack calls probeStackWords through the trampoline with the given
// stack words.
func callProbeStack(t *testing.T, stack []uintptr) probeWordsResult {
	t.Helper()
	out := new(probeWordsResult)
	probeWordsSink = out // forces out to the heap; see probeWordsSink
	fn := probeStackWordsRaw
	if fn == 0 {
		t.Fatal("probeStackWordsRaw is 0")
	}
	var gpr [8]uintptr
	gpr[0] = uintptr(unsafe.Pointer(out))
	gpr[1] = uintptr(len(stack))
	var fpr [8]uint64
	CallNFloatErrno(fn, gpr, fpr, stack, 0, 0)
	runtime.KeepAlive(out)
	runtime.KeepAlive(stack)
	return *out
}

// TestCallNFloatErrnoCopiesStackWordsIntoPool checks that each call gets its
// own stack words: the trampoline copies them into the pooled block, and the
// pool is reused across calls of different and equal lengths.
func TestCallNFloatErrnoCopiesStackWordsIntoPool(t *testing.T) {
	lengths := []int{1, 7, 8, 16, 17, 64, 17, 8, 1, 8192, 7, 64, 17, 8192}
	for iter, n := range lengths {
		stack := make([]uintptr, n)
		for i := range stack {
			stack[i] = uintptr(iter+1)<<32 + uintptr(i)*0x9e3779b97f4a7c15 + uintptr(i)
		}
		out := callProbeStack(t, stack)
		if out.SP%16 != 0 {
			t.Errorf("call %d (%d words): SP = %#x, not 16-byte aligned", iter, n, out.SP)
		}
		if out.First != stack[0] || out.Mid != stack[n/2] || out.Last != stack[n-1] {
			t.Errorf("call %d (%d words): callee read %#x/%#x/%#x, want %#x/%#x/%#x", iter, n,
				out.First, out.Mid, out.Last, stack[0], stack[n/2], stack[n-1])
		}
	}
}

// callLocalStack passes stack words held in a local array, which can live on
// the goroutine stack: CallNFloatErrno copies them into the pooled block
// before the C call, so the callee still sees them.
func callLocalStack(t *testing.T, seed uintptr, n int) probeWordsResult {
	t.Helper()
	var local [24]uintptr
	for i := range n {
		local[i] = seed + uintptr(i)
	}
	return callProbeStack(t, local[:n])
}

func TestCallNFloatErrnoCopiesLocalStackWords(t *testing.T) {
	for iter := range 8 {
		n := 9 + iter
		seed := uintptr(iter+1) * 0x10001
		out := callLocalStack(t, seed, n)
		if out.First != seed || out.Mid != seed+uintptr(n/2) || out.Last != seed+uintptr(n-1) {
			t.Errorf("call %d (%d words): callee read %#x/%#x/%#x, want %#x/%#x/%#x", iter, n,
				out.First, out.Mid, out.Last, seed, seed+uintptr(n/2), seed+uintptr(n-1))
		}
	}
}

// TestCallNFloatErrnoRefillOnlyThePool checks that a stack-argument call on a
// fresh pool block allocates only the block itself: the block carries its own
// small stack-word array, so the words cost no separate allocation.
func TestCallNFloatErrnoRefillOnlyThePool(t *testing.T) {
	fn := probeStackWordsRaw
	if fn == 0 {
		t.Fatal("probeStackWordsRaw is 0")
	}
	out := new(probeWordsResult)
	probeWordsSink = out
	words := []uintptr{0x1111, 0x2222, 0x3333, 0x4444}
	var gpr [8]uintptr
	gpr[0] = uintptr(unsafe.Pointer(out))
	gpr[1] = uintptr(len(words))
	var fpr [8]uint64
	call := func() {
		CallNFloatErrno(fn, gpr, fpr, words, 0, 0)
		runtime.KeepAlive(out)
		runtime.KeepAlive(words)
	}
	call()
	if out.First != words[0] || out.Last != words[len(words)-1] {
		t.Fatalf("probe read %#x..%#x, want %#x..%#x", out.First, out.Last, words[0], words[len(words)-1])
	}
	if n := testing.AllocsPerRun(100, call); n != 0 {
		t.Errorf("%v allocations per call in steady state, want 0", n)
	}
	// On a fresh pool every call makes the pool's block. Hold the warmed
	// blocks aside so each measured call has to make a new one; a call with
	// stack words must allocate no more than a call without: the words fit in
	// the block itself.
	held := make([]*syscallArgs, 0, 128)
	defer func() {
		for _, a := range held {
			syscallArgsPool.Put(a)
		}
	}()
	fresh := func(stack []uintptr) float64 {
		return testing.AllocsPerRun(20, func() {
			held = append(held, syscallArgsPool.Get().(*syscallArgs))
			var g [8]uintptr
			g[0] = gpr[0]
			g[1] = uintptr(len(stack))
			CallNFloatErrno(fn, g, fpr, stack, 0, 0)
			runtime.KeepAlive(out)
			runtime.KeepAlive(stack)
		})
	}
	plain, stacked := fresh(nil), fresh(words)
	if stacked != plain {
		t.Errorf("on a fresh pool block: a stack-argument call allocated %v times per call, a call without stack words %v; the words must add none",
			stacked, plain)
	}
}

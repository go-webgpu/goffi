// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build arm64

package arm64

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// stackProbeResult is what stackArgsProbe records from the C-ABI side.
type stackProbeResult struct {
	SP    uintptr
	First uintptr
	Mid   uintptr
	Last  uintptr
}

// stackArgsProbeRaw is the raw C-ABI address of the probe in
// stack_copy_test.s (no Go ABI wrapper): X0 is the output pointer, X1 the
// number of stack words, and the words start at SP, as at any C call.
var stackArgsProbeRaw unsafe.Pointer

// readSP returns the stack and frame pointers at entry, to check that a call
// restores them.
//
//go:noescape
func readSP() (stack, frame uintptr)

// probeStack calls stackArgsProbe with the output pointer, the word count and
// six filler register arguments, then the given stack words.
func probeStack(t *testing.T, words []int64) stackProbeResult {
	t.Helper()
	var out stackProbeResult
	outPtr := unsafe.Pointer(&out)
	n := uintptr(len(words))
	const fillers = 6
	var filler [fillers]int64
	argTypes := make([]*types.TypeDescriptor, 0, 2+fillers+len(words))
	avalue := make([]unsafe.Pointer, 0, 2+fillers+len(words))
	argTypes = append(argTypes, types.PointerTypeDescriptor, types.UInt64TypeDescriptor)
	avalue = append(avalue, unsafe.Pointer(&outPtr), unsafe.Pointer(&n))
	for i := range filler {
		filler[i] = int64(i+1) * 101
		argTypes = append(argTypes, types.SInt64TypeDescriptor)
		avalue = append(avalue, unsafe.Pointer(&filler[i]))
	}
	for i := range words {
		argTypes = append(argTypes, types.SInt64TypeDescriptor)
		avalue = append(avalue, unsafe.Pointer(&words[i]))
	}
	cif := &types.CallInterface{
		ArgCount:   len(argTypes),
		ArgTypes:   argTypes,
		ReturnType: types.VoidTypeDescriptor,
	}
	if stackArgsProbeRaw == nil {
		t.Fatal("stackArgsProbeRaw is nil")
	}
	if _, err := (&Implementation{}).Execute(cif, stackArgsProbeRaw, nil, avalue, 0); err != nil {
		t.Fatalf("Execute with %d stack words: %v", len(words), err)
	}
	runtime.KeepAlive(&out)
	runtime.KeepAlive(&outPtr)
	runtime.KeepAlive(&filler)
	return out
}

// TestExecuteCopiesStackWordsAtBoundaries checks the sizes around the old
// 56-byte trampoline limit, the local stack buffer and the 64 KiB bound: the
// callee reads the first, middle and last words at SP and SP stays 16-byte
// aligned at the call.
func TestExecuteCopiesStackWordsAtBoundaries(t *testing.T) {
	// 7 words = 56 bytes was the old limit; 8 = 64 is the first size past it;
	// 16 fills the local array; 17 is the first grown area; 8192 is 64 KiB.
	for _, n := range []int{7, 8, 16, 17, 8192} {
		words := make([]int64, n)
		for i := range words {
			words[i] = int64(0x1000+i) * 3
		}
		out := probeStack(t, words)
		if out.SP%16 != 0 {
			t.Errorf("%d words: SP = %#x, not 16-byte aligned", n, out.SP)
		}
		if out.First != uintptr(words[0]) || out.Mid != uintptr(words[n/2]) || out.Last != uintptr(words[n-1]) {
			t.Errorf("%d words: callee read %#x/%#x/%#x, want %#x/%#x/%#x", n,
				out.First, out.Mid, out.Last, uintptr(words[0]), uintptr(words[n/2]), uintptr(words[n-1]))
		}
	}
}

// TestExecuteRestoresSPAndFP checks that calls leave the caller's SP and FP
// as they were, on normal exits with stack arguments and on error exits, and
// that a call still works after an error.
func TestExecuteRestoresSPAndFP(t *testing.T) {
	// Warm up so the first Execute call's frame is already within this
	// goroutine's stack and no later call moves the frame the readings compare.
	probeStack(t, make([]int64, 17))

	sp0, fp0 := readSP()
	if sp0 == 0 || sp0%16 != 0 || fp0 == 0 {
		t.Fatalf("readSP = (%#x, %#x), want a non-zero 16-byte aligned SP and a non-zero FP", sp0, fp0)
	}
	words := make([]int64, 17)
	for i := range words {
		words[i] = int64(i) - 8
	}
	probeStack(t, words)
	sp1, fp1 := readSP()
	if sp1 != sp0 || fp1 != fp0 {
		t.Errorf("after a stack-argument call: SP %#x -> %#x, FP %#x -> %#x", sp0, sp1, fp0, fp1)
	}

	fn := stackArgsProbeRaw
	const overN = 8 + 8193 // 65544 bytes of stack, 8 more than the call path copies
	over := &types.CallInterface{
		ArgTypes:   repeatTD(types.DoubleTypeDescriptor, overN),
		ArgCount:   overN,
		ReturnType: types.VoidTypeDescriptor,
	}
	vals := make([]float64, overN)
	avalue := make([]unsafe.Pointer, overN)
	for i := range vals {
		avalue[i] = unsafe.Pointer(&vals[i])
	}
	if _, err := (&Implementation{}).Execute(over, fn, nil, avalue, 0); err == nil {
		t.Error("65544 bytes of stack arguments: accepted")
	}
	big := &types.TypeDescriptor{Kind: types.UInt8Type, Size: maxArgBytes + 1}
	bigCif := &types.CallInterface{
		ArgTypes:   []*types.TypeDescriptor{big},
		ArgCount:   1,
		ReturnType: types.VoidTypeDescriptor,
	}
	bigVal := unsafe.Pointer(&big)
	if _, err := (&Implementation{}).Execute(bigCif, fn, nil, []unsafe.Pointer{unsafe.Pointer(&bigVal)}, 0); err == nil {
		t.Error("an argument over the call path's size bound: accepted")
	}
	sp2, fp2 := readSP()
	if sp2 != sp0 || fp2 != fp0 {
		t.Errorf("after error exits: SP %#x -> %#x, FP %#x -> %#x", sp0, sp2, fp0, fp2)
	}
	probeStack(t, words)
}

// TestExecuteRejectsWrappedArgumentSize checks a hand-built CallInterface
// whose later scalar has a size near the top of uintptr: the stack sum must
// not wrap into a small need and panic while the stack area is sized.
func TestExecuteRejectsWrappedArgumentSize(t *testing.T) {
	const stackArgs = 17 // past the 16-word local array, so the area would be sized again
	for _, size := range []uintptr{^uintptr(0) - 135, ^uintptr(0) - 119} {
		args := make([]*types.TypeDescriptor, 0, 8+stackArgs+1)
		for range 8 + stackArgs {
			args = append(args, types.SInt64TypeDescriptor)
		}
		args = append(args, &types.TypeDescriptor{Kind: types.UInt8Type, Size: size})
		cif := &types.CallInterface{
			ArgTypes:   args,
			ArgCount:   len(args),
			ReturnType: types.VoidTypeDescriptor,
		}
		vals := make([]int64, 8+stackArgs)
		avalue := make([]unsafe.Pointer, len(args))
		for i := range avalue {
			avalue[i] = unsafe.Pointer(&vals[i%len(vals)])
		}
		if _, err := (&Implementation{}).Execute(cif, stackArgsProbeRaw, nil, avalue, 0); err == nil {
			t.Errorf("argument of size %#x: accepted", size)
		}
	}
}

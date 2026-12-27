// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux || darwin || freebsd || windows

package ffi

import (
	"errors"
	"math"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// A caller makes one call: through CallFunction or PreparedCall.Call.
type caller func(t *testing.T, cif *types.CallInterface, fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) syscall.Errno

func callFunction(t *testing.T, cif *types.CallInterface, fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) syscall.Errno {
	t.Helper()
	errno, err := CallFunction(cif, fn, rvalue, avalue)
	if err != nil {
		t.Fatal(err)
	}
	return errno
}

func callPrepared(t *testing.T, cif *types.CallInterface, fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) syscall.Errno {
	t.Helper()
	p, err := NewPreparedCall(cif)
	if err != nil {
		t.Fatal(err)
	}
	errno, err := p.Call(fn, rvalue, avalue)
	if err != nil {
		t.Fatal(err)
	}
	return errno
}

func libSymbol(t *testing.T, lib, name string) unsafe.Pointer {
	t.Helper()
	h, err := LoadLibrary(lib)
	if err != nil {
		t.Fatal(err)
	}
	fn, err := GetSymbol(h, name)
	if err != nil {
		t.Fatal(err)
	}
	return fn
}

func prepareCIF(t *testing.T, nfixed int, ret *types.TypeDescriptor, args ...*types.TypeDescriptor) *types.CallInterface {
	t.Helper()
	cif := &types.CallInterface{}
	var err error
	if nfixed < 0 {
		err = PrepareCallInterface(cif, systemConvention(), ret, args)
	} else {
		err = PrepareVariadicCallInterface(cif, systemConvention(), nfixed, ret, args)
	}
	if err != nil {
		t.Fatal(err)
	}
	return cif
}

func sprintfName() string {
	if runtime.GOOS == "windows" {
		return "_snprintf"
	}
	return "snprintf"
}

// scalarCalls call C library functions with scalar signatures through a
// caller and check what they return.
var scalarCalls = []struct {
	name string
	run  func(t *testing.T, call caller)
}{
	{"abs", func(t *testing.T, call caller) {
		cif := prepareCIF(t, -1, types.SInt32TypeDescriptor, types.SInt32TypeDescriptor)
		arg, r := int32(-42), int32(0)
		call(t, cif, libSymbol(t, systemLibC(t), "abs"), unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&arg)})
		if r != 42 {
			t.Errorf("abs(-42) = %d", r)
		}
	}},
	{"abs/int8", func(t *testing.T, call caller) {
		if runtime.GOOS == "windows" {
			t.Skip("Win64 leaves the upper bits of a narrow argument undefined; goffi zero-extends it")
		}
		cif := prepareCIF(t, -1, types.SInt32TypeDescriptor, types.SInt8TypeDescriptor)
		arg, r := int8(-5), int32(0)
		call(t, cif, libSymbol(t, systemLibC(t), "abs"), unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&arg)})
		if r != 5 {
			t.Errorf("abs(int8(-5)) = %d, want 5: the argument was not sign-extended", r)
		}
	}},
	{"strlen", func(t *testing.T, call caller) {
		cif := prepareCIF(t, -1, types.UInt64TypeDescriptor, types.PointerTypeDescriptor)
		s := []byte("goffi\x00")
		p, r := unsafe.Pointer(&s[0]), uint64(0)
		call(t, cif, libSymbol(t, systemLibC(t), "strlen"), unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&p)})
		if r != 5 {
			t.Errorf("strlen = %d", r)
		}
	}},
	{"memcmp", func(t *testing.T, call caller) {
		cif := prepareCIF(t, -1, types.SInt32TypeDescriptor,
			types.PointerTypeDescriptor, types.PointerTypeDescriptor, types.UInt64TypeDescriptor)
		a, b := []byte("goffi"), []byte("goffj")
		pa, pb, n, r := unsafe.Pointer(&a[0]), unsafe.Pointer(&b[0]), uint64(5), int32(0)
		call(t, cif, libSymbol(t, systemLibC(t), "memcmp"), unsafe.Pointer(&r),
			[]unsafe.Pointer{unsafe.Pointer(&pa), unsafe.Pointer(&pb), unsafe.Pointer(&n)})
		if r >= 0 {
			t.Errorf("memcmp = %d, want < 0", r)
		}
	}},
	{"pow", func(t *testing.T, call caller) {
		cif := prepareCIF(t, -1, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor)
		x, y, r := 2.0, 10.0, 0.0
		call(t, cif, libSymbol(t, systemLibM(t), "pow"), unsafe.Pointer(&r),
			[]unsafe.Pointer{unsafe.Pointer(&x), unsafe.Pointer(&y)})
		if r != 1024 {
			t.Errorf("pow(2, 10) = %v", r)
		}
	}},
	{"ldexpf", func(t *testing.T, call caller) {
		if runtime.GOOS == "windows" {
			t.Skip("msvcrt has no ldexpf")
		}
		cif := prepareCIF(t, -1, types.FloatTypeDescriptor, types.FloatTypeDescriptor, types.SInt32TypeDescriptor)
		x, e, r := float32(1.5), int32(3), float32(0)
		call(t, cif, libSymbol(t, systemLibM(t), "ldexpf"), unsafe.Pointer(&r),
			[]unsafe.Pointer{unsafe.Pointer(&x), unsafe.Pointer(&e)})
		if r != 12 {
			t.Errorf("ldexpf(1.5, 3) = %v", r)
		}
	}},
	{"srand", func(t *testing.T, call caller) {
		cif := prepareCIF(t, -1, types.VoidTypeDescriptor, types.UInt32TypeDescriptor)
		seed := uint32(1)
		call(t, cif, libSymbol(t, systemLibC(t), "srand"), nil, []unsafe.Pointer{unsafe.Pointer(&seed)})
	}},
	{"snprintf", func(t *testing.T, call caller) {
		// Variadic ints and doubles after the fixed arguments, past the
		// argument registers on every target, so some go on the stack. The
		// generic path takes 56 bytes of stack arguments on arm64, where
		// Apple passes every variadic argument on the stack and Windows
		// passes them in x0-x7, then on the stack.
		nint, ndouble := 8, 10
		switch {
		case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
			nint, ndouble = 3, 4
		case runtime.GOOS == "windows" && runtime.GOARCH == "arm64":
			nint, ndouble = 4, 8
		}
		args := []*types.TypeDescriptor{types.PointerTypeDescriptor, types.UInt64TypeDescriptor, types.PointerTypeDescriptor}
		buf := make([]byte, 256)
		format := []byte(strings.Repeat("%d ", nint) + strings.TrimSuffix(strings.Repeat("%.1f ", ndouble), " ") + "\x00")
		pbuf, size, pformat := unsafe.Pointer(&buf[0]), uint64(len(buf)), unsafe.Pointer(&format[0])
		avalue := []unsafe.Pointer{unsafe.Pointer(&pbuf), unsafe.Pointer(&size), unsafe.Pointer(&pformat)}
		ints := make([]int32, nint)
		for i := range ints {
			ints[i] = int32(i - 3)
			args = append(args, types.SInt32TypeDescriptor)
			avalue = append(avalue, unsafe.Pointer(&ints[i]))
		}
		doubles := make([]float64, ndouble)
		for i := range doubles {
			doubles[i] = float64(i) + 0.5
			args = append(args, types.DoubleTypeDescriptor)
			avalue = append(avalue, unsafe.Pointer(&doubles[i]))
		}
		cif := prepareCIF(t, 3, types.SInt32TypeDescriptor, args...)
		var r int32
		call(t, cif, libSymbol(t, systemLibC(t), sprintfName()), unsafe.Pointer(&r), avalue)
		var want []string
		for _, v := range ints {
			want = append(want, strconv.Itoa(int(v)))
		}
		for _, v := range doubles {
			want = append(want, strconv.FormatFloat(v, 'f', 1, 64))
		}
		if got := string(buf[:max(0, int(r))]); got != strings.Join(want, " ") {
			t.Errorf("snprintf wrote %q (%d), want %q", got, r, strings.Join(want, " "))
		}
	}},
}

func TestPreparedCallMatchesCallFunction(t *testing.T) {
	for _, c := range scalarCalls {
		t.Run(c.name, func(t *testing.T) {
			c.run(t, callFunction)
			c.run(t, callPrepared)
		})
	}
}

// openENOENT calls open on a path that does not exist and returns errno.
func openENOENT(t *testing.T, call caller) syscall.Errno {
	cif := prepareCIF(t, -1, types.SInt32TypeDescriptor, types.PointerTypeDescriptor, types.SInt32TypeDescriptor)
	path := []byte("/goffi_test_nonexistent_path_abc\x00")
	p, flags, r := unsafe.Pointer(&path[0]), int32(0), int32(0)
	errno := call(t, cif, libSymbol(t, systemLibC(t), "open"), unsafe.Pointer(&r),
		[]unsafe.Pointer{unsafe.Pointer(&p), unsafe.Pointer(&flags)})
	if r != -1 {
		t.Fatalf("open returned %d", r)
	}
	return errno
}

// setLastError calls SetLastError(code) and returns errno.
func setLastError(t *testing.T, call caller, code uint32) syscall.Errno {
	cif := prepareCIF(t, -1, types.VoidTypeDescriptor, types.UInt32TypeDescriptor)
	return call(t, cif, libSymbol(t, "kernel32.dll", "SetLastError"), nil, []unsafe.Pointer{unsafe.Pointer(&code)})
}

// checkErrno checks that call reports errno the way CallFunction does:
// errno after open fails, and on windows/amd64 the thread's last error.
func checkErrno(t *testing.T, call caller) {
	switch {
	case runtime.GOOS == "windows" && runtime.GOARCH == "amd64":
		for _, code := range []uint32{2, 0, 0x20000001} { // 2 is ERROR_FILE_NOT_FOUND
			if errno := setLastError(t, call, code); uint32(errno) != code {
				t.Errorf("SetLastError(%#x): errno %#x", code, uint32(errno))
			}
		}
	case runtime.GOOS != "windows":
		if errno := openENOENT(t, call); errno != syscall.ENOENT {
			t.Errorf("open: errno %v, want ENOENT", errno)
		}
	default:
		t.Skip("CallFunction reports no errno here")
	}
}

func TestPreparedCallErrno(t *testing.T) { checkErrno(t, callPrepared) }

func TestPreparedCallDoesNotAllocate(t *testing.T) {
	cif := prepareCIF(t, -1, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor)
	p, err := NewPreparedCall(cif)
	if err != nil {
		t.Fatal(err)
	}
	fn := libSymbol(t, systemLibM(t), "pow")
	x, y, r := 2.0, 0.5, 0.0
	avalue := []unsafe.Pointer{unsafe.Pointer(&x), unsafe.Pointer(&y)}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := p.Call(fn, unsafe.Pointer(&r), avalue); err != nil {
			t.Fatal(err)
		}
	})
	if r != math.Sqrt2 {
		t.Errorf("pow(2, 0.5) = %v", r)
	}
	if allocs != 0 {
		t.Errorf("%v allocations per call, want 0", allocs)
	}
}

func TestPreparedCallErrors(t *testing.T) {
	var invalid *InvalidCallInterfaceError
	if _, err := NewPreparedCall(nil); !errors.As(err, &invalid) {
		t.Errorf("NewPreparedCall(nil): %v", err)
	}
	if _, err := NewPreparedCall(&types.CallInterface{}); !errors.As(err, &invalid) {
		t.Errorf("NewPreparedCall with no return type: %v", err)
	}
	cif := prepareCIF(t, -1, types.SInt32TypeDescriptor, types.SInt32TypeDescriptor)
	p, err := NewPreparedCall(cif)
	if err != nil {
		t.Fatal(err)
	}
	arg, r := int32(1), int32(0)
	if _, err := p.Call(nil, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&arg)}); !errors.As(err, &invalid) {
		t.Errorf("nil fn: %v", err)
	}
	abs := libSymbol(t, systemLibC(t), "abs")
	if _, err := p.Call(abs, unsafe.Pointer(&r), nil); !errors.As(err, &invalid) {
		t.Errorf("no arguments: %v", err)
	}

	// p keeps its own copy of the argument types.
	cif.ArgTypes[0] = types.DoubleTypeDescriptor
	arg = -7
	if _, err := p.Call(abs, unsafe.Pointer(&r), []unsafe.Pointer{unsafe.Pointer(&arg)}); err != nil || r != 7 {
		t.Errorf("after changing cif: abs(-7) = %d, %v", r, err)
	}
}

// TestPreparedCallPlansScalars checks that a call with scalar arguments
// gets a plan where the call path has one, so that the tests above run it.
func TestPreparedCallPlansScalars(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("no plans here")
	}
	if checkCgoRuntime() != nil {
		t.Skip("no C runtime")
	}
	cif := prepareCIF(t, -1, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor, types.DoubleTypeDescriptor)
	p, err := NewPreparedCall(cif)
	if err != nil {
		t.Fatal(err)
	}
	if p.plan == nil {
		t.Fatal("a call with scalar arguments has no plan")
	}
}

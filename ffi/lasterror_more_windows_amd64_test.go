// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build windows && amd64

package ffi

import (
	"runtime"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

func lastErrorProcs(t *testing.T) (set, pid unsafe.Pointer, setCif, pidCif *types.CallInterface) {
	t.Helper()
	k32, err := LoadLibrary("kernel32.dll")
	if err != nil {
		t.Fatal(err)
	}
	if set, err = GetSymbol(k32, "SetLastError"); err != nil {
		t.Fatal(err)
	}
	if pid, err = GetSymbol(k32, "GetCurrentProcessId"); err != nil {
		t.Fatal(err)
	}
	setCif, pidCif = &types.CallInterface{}, &types.CallInterface{}
	if err := PrepareCallInterface(setCif, types.DefaultCall, types.VoidTypeDescriptor,
		[]*types.TypeDescriptor{types.UInt32TypeDescriptor}); err != nil {
		t.Fatal(err)
	}
	if err := PrepareCallInterface(pidCif, types.DefaultCall, types.UInt32TypeDescriptor, nil); err != nil {
		t.Fatal(err)
	}
	return set, pid, setCif, pidCif
}

// A function that does not set the last-error value reports 0, not what a
// previous call left on the thread: SyscallN clears it before each call.
func TestWindows_LastErrorNotStale(t *testing.T) {
	set, pid, setCif, pidCif := lastErrorProcs(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	v := uint32(5)
	if errno, err := CallFunction(setCif, set, nil, []unsafe.Pointer{unsafe.Pointer(&v)}); err != nil || errno != 5 {
		t.Fatalf("SetLastError(5): errno=%d err=%v", errno, err)
	}
	var id uint32
	if errno, err := CallFunction(pidCif, pid, unsafe.Pointer(&id), nil); err != nil || errno != 0 {
		t.Fatalf("GetCurrentProcessId after SetLastError(5): errno=%d err=%v, want 0", errno, err)
	}
}

// Some Win32 functions set the last-error value on success, so errno is
// meaningful only when the function reports failure; goffi returns what
// syscall.Proc.Call returns.
func TestWindows_LastErrorNonzeroOnSuccess(t *testing.T) {
	k32, err := LoadLibrary("kernel32.dll")
	if err != nil {
		t.Fatal(err)
	}
	create, err := GetSymbol(k32, "CreateEventW")
	if err != nil {
		t.Fatal(err)
	}
	ptr := types.PointerTypeDescriptor
	var cif types.CallInterface
	if err = PrepareCallInterface(&cif, types.DefaultCall, ptr,
		[]*types.TypeDescriptor{ptr, types.SInt32TypeDescriptor, types.SInt32TypeDescriptor, ptr}); err != nil {
		t.Fatal(err)
	}
	name, _ := syscall.UTF16PtrFromString("goffi-test-lasterror-event")
	var attrs unsafe.Pointer
	var zero int32
	np := unsafe.Pointer(name)
	av := []unsafe.Pointer{unsafe.Pointer(&attrs), unsafe.Pointer(&zero), unsafe.Pointer(&zero), unsafe.Pointer(&np)}
	var h1, h2 syscall.Handle
	if _, err = CallFunction(&cif, create, unsafe.Pointer(&h1), av); err != nil || h1 == 0 {
		t.Fatalf("first CreateEventW: handle=%#x err=%v", h1, err)
	}
	defer syscall.CloseHandle(h1)
	errno, err := CallFunction(&cif, create, unsafe.Pointer(&h2), av)
	if err != nil || h2 == 0 {
		t.Fatalf("second CreateEventW: handle=%#x err=%v", h2, err)
	}
	defer syscall.CloseHandle(h2)
	if errno != syscall.ERROR_ALREADY_EXISTS {
		t.Fatalf("second CreateEventW succeeded with errno %d, want ERROR_ALREADY_EXISTS", errno)
	}
}

// Each call's errno is its own, also with goroutines moving between threads.
func TestWindows_LastErrorGoroutines(t *testing.T) {
	set, pid, setCif, pidCif := lastErrorProcs(t)
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(8))
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 500 {
				v := uint32(1000 + g*10000 + i)
				errno, err := CallFunction(setCif, set, nil, []unsafe.Pointer{unsafe.Pointer(&v)})
				runtime.Gosched()
				var id uint32
				e2, err2 := CallFunction(pidCif, pid, unsafe.Pointer(&id), nil)
				if err != nil || err2 != nil || uint32(errno) != v || e2 != 0 {
					errs <- "mismatch"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

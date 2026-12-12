// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && (amd64 || arm64)

package ffi

// Stress tests for callbacks from C into Go: many C threads and goroutines at
// once, the garbage collector running throughout, every registered slot
// answering for itself, and deep Go -> C -> Go reentry. The C side
// (testdata/structtest.c, cbx_*) checks every result and counts the wrong
// ones, so a corrupted value fails the test even when Go cannot see it.
//
// Each test runs for both ways a callback is dispatched: the direct fast path
// NewCallback takes for these signatures, and the reflect path. -short runs a
// tenth of the calls; GOFFI_STRESS=k runs k times as many (go test -run
// Stress).

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// cFn is a C function from the test library with its call interface
// prepared once, for calls in a loop or from many goroutines.
type cFn struct {
	sym unsafe.Pointer
	cif types.CallInterface
}

func newCFn(tb testing.TB, name string, ret *types.TypeDescriptor, args ...*types.TypeDescriptor) *cFn {
	tb.Helper()
	requireStructLib(tb)
	sym, err := GetSymbol(structTestLib, name)
	if err != nil {
		tb.Fatal(err)
	}
	f := &cFn{sym: sym}
	if err := PrepareCallInterface(&f.cif, types.DefaultCall, ret, args); err != nil {
		tb.Fatal(err)
	}
	return f
}

// call calls the function; it is safe for concurrent use. It reports a
// failure with Error, not Fatal, so that it may run on any goroutine.
func (f *cFn) call(tb testing.TB, rvalue unsafe.Pointer, args ...unsafe.Pointer) {
	if _, err := CallFunction(&f.cif, f.sym, rvalue, args); err != nil {
		tb.Error(err)
	}
}

var (
	tPtr = types.PointerTypeDescriptor
	tI64 = types.SInt64TypeDescriptor
	tU64 = types.UInt64TypeDescriptor
)

// cbxU2Want is cbx_u2_want in testdata/structtest.c: what a u2 callback
// returns, and what C checks it against.
func cbxU2Want(a, b uintptr) uintptr { return a*2654435761 ^ b }

// cbxU8Sum is the u8 callback, cbx_u8_want in testdata/structtest.c: each
// argument has its own weight, so a swapped or misread one changes the result.
func cbxU8Sum(a0, a1, a2, a3, a4, a5, a6, a7 uintptr) uintptr {
	return a0 + 2*a1 + 3*a2 + 4*a3 + 5*a4 + 6*a5 + 7*a6 + 8*a7
}

// stressSink keeps the callbacks' allocations alive until the next one.
var stressSink atomic.Pointer[[]byte]

// stressU2 is a u2 callback body that also allocates now and then, so that
// the garbage collector has work while callbacks run on C threads.
func stressU2(a, b uintptr) uintptr {
	if a%512 == 0 {
		buf := make([]byte, 256+a%1024)
		stressSink.Store(&buf)
	}
	return cbxU2Want(a, b)
}

// callbackKind names a way to dispatch a callback, for subtests.
type callbackKind struct {
	name     string
	register func(fn any) uintptr
}

var callbackKinds = []callbackKind{
	{"fast", NewCallback},
	{"reflect", func(fn any) uintptr { return newCallback(fn, false) }},
}

// stressCalls scales a call count: a tenth with -short, GOFFI_STRESS times
// as many when that is set.
func stressCalls(tb testing.TB, n int64) int64 {
	tb.Helper()
	if testing.Short() {
		n /= 10
	}
	if s := os.Getenv("GOFFI_STRESS"); s != "" {
		k, err := strconv.ParseInt(s, 10, 64)
		if err != nil || k < 1 {
			tb.Fatalf("GOFFI_STRESS=%q: want a positive integer", s)
		}
		n *= k
	}
	return max(n, 1)
}

// gcChurn runs the garbage collector and allocates until the returned stop
// function is called, which waits for it to finish.
func gcChurn() (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var keep [][]byte
		for {
			select {
			case <-done:
				return
			default:
			}
			keep = append(keep, make([]byte, 4096))
			if len(keep) > 256 {
				keep = nil
			}
			runtime.GC()
		}
	}()
	return func() { close(done); wg.Wait() }
}

// Many C threads, none of which Go has seen before, call back at once while
// the garbage collector runs and other goroutines register new callbacks.
func TestCallbackStress_CThreads(t *testing.T) {
	requireStructLib(t)
	threads := newCFn(t, "cbx_threads", tI64, tPtr, tPtr, tU64, tI64, tI64)
	const nThreads = 16
	n := stressCalls(t, 20000)

	for _, kind := range callbackKinds {
		t.Run(kind.name, func(t *testing.T) {
			u2 := kind.register(stressU2)
			u8 := kind.register(cbxU8Sum)

			defer gcChurn()()
			var reg sync.WaitGroup
			defer reg.Wait()
			for range 4 {
				reg.Add(1)
				go func() {
					defer reg.Done()
					for i := range 4 {
						if kind.register(func(a, b uintptr) uintptr { return a + b + uintptr(i) }) == 0 {
							t.Error("NewCallback returned 0")
						}
					}
				}()
			}

			for _, c := range []struct {
				name   string
				u2, u8 uintptr // C function pointers; 0 passes NULL
			}{
				{"u2", u2, 0},
				{"u8", 0, u8},
			} {
				base, nt := uint64(1)<<40, int64(nThreads)
				var bad int64
				threads.call(t, unsafe.Pointer(&bad),
					unsafe.Pointer(&c.u2), unsafe.Pointer(&c.u8),
					unsafe.Pointer(&base), unsafe.Pointer(&nt), unsafe.Pointer(&n))
				switch {
				case bad < 0:
					t.Fatalf("%s: C could not start %d threads", c.name, nThreads)
				case bad > 0:
					t.Errorf("%s: %d of %d callback results were wrong", c.name, bad, nThreads*n)
				}
			}
		})
	}
}

// Many goroutines call into C at once, each C call making many callbacks,
// while the garbage collector runs.
func TestCallbackStress_Goroutines(t *testing.T) {
	requireStructLib(t)
	checkU2 := newCFn(t, "cbx_check_u2", tI64, tPtr, tU64, tI64)
	checkU8 := newCFn(t, "cbx_check_u8", tI64, tPtr, tI64)
	goroutines := 4 * runtime.GOMAXPROCS(0)
	n := stressCalls(t, 5000)

	for _, kind := range callbackKinds {
		t.Run(kind.name, func(t *testing.T) {
			u2 := kind.register(stressU2)
			u8 := kind.register(cbxU8Sum)
			defer gcChurn()()

			var wg sync.WaitGroup
			for g := range goroutines {
				wg.Add(1)
				go func() {
					defer wg.Done()
					tag := uint64(g) << 32
					var badU2, badU8 int64
					checkU2.call(t, unsafe.Pointer(&badU2),
						unsafe.Pointer(&u2), unsafe.Pointer(&tag), unsafe.Pointer(&n))
					checkU8.call(t, unsafe.Pointer(&badU8),
						unsafe.Pointer(&u8), unsafe.Pointer(&n))
					if badU2 != 0 || badU8 != 0 {
						t.Errorf("goroutine %d: %d u2 and %d u8 results wrong of %d each",
							g, badU2, badU8, n)
					}
				}()
			}
			wg.Wait()
		})
	}
}

// Each of many callbacks, registered both ways, answers for its own slot
// when C calls them in a shuffled order: a wrong index computed by the
// trampoline or the dispatcher would call another slot's function.
func TestCallbackStress_EverySlotIsItsOwn(t *testing.T) {
	requireStructLib(t)
	checkEach := newCFn(t, "cbx_check_each", tI64, tPtr, tI64, tI64)
	const slots = 64
	rounds := stressCalls(t, 200)

	var misrouted atomic.Int64
	fns := make([]uintptr, slots)
	for k := range fns {
		body := func(a, b uintptr) uintptr {
			if a != uintptr(k) {
				misrouted.Add(1)
			}
			return cbxU2Want(a, b)
		}
		fns[k] = callbackKinds[k%len(callbackKinds)].register(body)
	}
	for k := 1; k < slots; k++ {
		if fns[k] == fns[k-1] {
			t.Fatalf("slots %d and %d share the address %#x", k-1, k, fns[k])
		}
	}

	table, n := unsafe.Pointer(&fns[0]), int64(slots)
	var bad int64
	checkEach.call(t, unsafe.Pointer(&bad), unsafe.Pointer(&table), unsafe.Pointer(&n), unsafe.Pointer(&rounds))
	runtime.KeepAlive(fns)
	if bad != 0 || misrouted.Load() != 0 {
		t.Errorf("%d of %d results wrong; %d calls reached another slot's function",
			bad, slots*rounds, misrouted.Load())
	}
}

// Go and C frames alternate hundreds deep: each callback calls C, which
// calls the callback again, and some levels grow the goroutine stack.
func TestCallbackStress_DeepReentry(t *testing.T) {
	requireStructLib(t)
	recurse := newCFn(t, "cbx_recurse", tU64, tPtr, tU64)
	const depth = 300

	for _, kind := range callbackKinds {
		t.Run(kind.name, func(t *testing.T) {
			var self uintptr
			self = kind.register(func(d, _ uintptr) uintptr {
				if d == 0 {
					return 0
				}
				if d%50 == 0 {
					growStack(16)
				}
				next := d - 1
				var r uint64
				recurse.call(t, unsafe.Pointer(&r), unsafe.Pointer(&self), unsafe.Pointer(&next))
				return uintptr(r)
			})

			// On a fresh goroutine, whose small stack must grow and move.
			done := make(chan uint64, 1)
			go func() {
				d := uint64(depth)
				var r uint64
				recurse.call(t, unsafe.Pointer(&r), unsafe.Pointer(&self), unsafe.Pointer(&d))
				done <- r
			}()
			if r := <-done; r != depth+1 {
				t.Errorf("cbx_recurse(%d) = %d, want %d", depth, r, depth+1)
			}
		})
	}
}

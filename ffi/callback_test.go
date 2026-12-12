//go:build ((linux && !android) || darwin || freebsd || netbsd) && (amd64 || arm64)

package ffi

import (
	"math"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

const callbackFloatRegCount = 8

func callbackEntrySize() uintptr {
	return trampolineEntryAddr(1) - trampolineEntryAddr(0)
}

func callbackIndex(ptr uintptr) uintptr {
	entrySize := callbackEntrySize()
	if entrySize == 0 {
		return 0
	}
	return (ptr - trampolineBaseAddr) / entrySize
}

func callbackIntRegCount() int {
	if runtime.GOARCH == "arm64" {
		return 8
	}
	return 6
}

func callbackIntRegIndex(i int) int {
	return callbackFloatRegCount + i
}

func callbackStackIndex(i int) int {
	return callbackFloatRegCount + callbackIntRegCount() + i
}

// Test basic callback registration.
func TestNewCallback_BasicRegistration(t *testing.T) {
	callback := func() {
		// Simple callback for registration test
	}

	ptr := NewCallback(callback)

	if ptr == 0 {
		t.Fatal("NewCallback returned nil pointer")
	}

	// Verify pointer is within expected range
	entrySize := callbackEntrySize()
	baseAddr := trampolineBaseAddr
	maxAddr := trampolineBaseAddr + uintptr(maxCallbacks)*entrySize

	if ptr < baseAddr || ptr >= maxAddr {
		t.Errorf("Callback pointer %x outside expected range [%x, %x)", ptr, baseAddr, maxAddr)
	}
}

// Test callback with integer arguments.
func TestCallback_IntegerArgs(t *testing.T) {
	var result int
	callback := func(a int, b int) {
		result = a + b
	}

	ptr := NewCallback(callback)
	if ptr == 0 {
		t.Fatal("NewCallback returned nil pointer")
	}

	// Simulate C calling the callback
	// We'll invoke callbackWrap directly to test argument marshaling
	idx := callbackIndex(ptr)

	// Create argument frame (System V AMD64 ABI)
	// Layout: [XMM0-7][RDI,RSI,RDX,RCX,R8,R9][stack...]
	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 10 // first int arg
	frame[callbackIntRegIndex(1)] = 20 // second int arg

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if result != 30 {
		t.Errorf("Expected result 30, got %d", result)
	}
}

// Test callback with integer return value.
func TestCallback_IntegerReturn(t *testing.T) {
	callback := func(a int, b int) int {
		return a * b
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 7 // first int arg
	frame[callbackIntRegIndex(1)] = 6 // second int arg

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	if args.result != 42 {
		t.Errorf("Expected result 42, got %d", args.result)
	}
}

// Test callback with float64 arguments.
func TestCallback_FloatArgs(t *testing.T) {
	var result float64
	callback := func(a float64, b float64) {
		result = a + b
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	// Float args go in XMM0-7
	f1 := 3.14
	f2 := 2.86
	frame[0] = *(*uintptr)(unsafe.Pointer(&f1)) // XMM0
	frame[1] = *(*uintptr)(unsafe.Pointer(&f2)) // XMM1

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	expected := 6.0
	if result < expected-0.001 || result > expected+0.001 {
		t.Errorf("Expected result ~%.2f, got %.2f", expected, result)
	}
}

// Test callback with float32 arguments.
func TestCallback_Float32Args(t *testing.T) {
	var result float32
	callback := func(a float32, b float32) float32 {
		result = a * b
		return result
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	// A float argument is single precision in the low 32 bits of XMMn / Sn,
	// not a double. Garbage in the upper half must be ignored.
	frame[0] = 0xDEADBEEF_00000000 | uintptr(math.Float32bits(2.5)) // XMM0 / S0
	frame[1] = uintptr(math.Float32bits(4.0))                       // XMM1 / S1

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	// A float result is single precision in the low 32 bits, upper bits zero;
	// the dispatcher hands this word to the caller in XMM0 / S0.
	if want := uintptr(math.Float32bits(10.0)); args.result != want {
		t.Errorf("result word = %#x, want %#x (float32 10.0)", args.result, want)
	}
	if result != 10.0 {
		t.Errorf("callback computed %v, want 10", result)
	}
}

// Test a float argument passed on the stack after the eight float registers:
// it occupies the low 4 bytes of an 8-byte slot (SysV, Linux/FreeBSD AAPCS64).
func TestCallback_Float32StackArg(t *testing.T) {
	var got float32
	callback := func(_, _, _, _, _, _, _, _ float64, ninth float32) {
		got = ninth
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackStackIndex(0)] = 0xFFFFFFFF_00000000 | uintptr(math.Float32bits(-6.5))

	callbackWrap(&callbackArgs{index: idx, args: unsafe.Pointer(&frame)})

	if got != -6.5 {
		t.Errorf("ninth float argument = %v, want -6.5", got)
	}
}

// Test that a float64 result is returned as its IEEE 754 bit pattern.
func TestCallback_Float64Return(t *testing.T) {
	callback := func(a float64) float64 { return a * 1.25 }

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[0] = uintptr(math.Float64bits(3.0)) // XMM0 / D0

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if want := uintptr(math.Float64bits(3.75)); args.result != want {
		t.Errorf("result word = %#x, want %#x (float64 3.75)", args.result, want)
	}
}

// Test that named float types are accepted as arguments.
func TestCallback_NamedFloatArgs(t *testing.T) {
	type celsius float32
	type meters float64
	var gotC celsius
	var gotM meters
	callback := func(c celsius, m meters) {
		gotC, gotM = c, m
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[0] = uintptr(math.Float32bits(21.5))
	frame[1] = uintptr(math.Float64bits(1.75))

	callbackWrap(&callbackArgs{index: idx, args: unsafe.Pointer(&frame)})

	if gotC != 21.5 || gotM != 1.75 {
		t.Errorf("callback received (%v, %v), want (21.5, 1.75)", gotC, gotM)
	}
}

// Test callback with mixed int and float arguments.
func TestCallback_MixedArgs(t *testing.T) {
	var result float64
	callback := func(count int, multiplier float64) float64 {
		return float64(count) * multiplier
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	// count (int) -> RDI (integer register)
	// multiplier (float64) -> XMM0 (float register)
	frame[callbackIntRegIndex(0)] = 5 // first int arg

	mult := 2.5
	frame[0] = *(*uintptr)(unsafe.Pointer(&mult)) // XMM0 = 2.5

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	// Result is float64, stored as bits in args.result
	result = *(*float64)(unsafe.Pointer(&args.result))

	expected := 12.5
	if result < expected-0.001 || result > expected+0.001 {
		t.Errorf("Expected result ~%.2f, got %.2f", expected, result)
	}
}

// Test callback with pointer argument.
func TestCallback_PointerArg(t *testing.T) {
	// The frame below plays the C caller and holds raw words. A Go pointer
	// stored there must be pinned, as for any Go pointer handed to C: as a
	// plain uintptr it is invisible to escape analysis, the target would stay
	// on the goroutine stack, and a stack copy before the dispatch would leave
	// the callback writing to the old stack.
	original := new(int)
	*original = 42
	var pinner runtime.Pinner
	pinner.Pin(original)
	defer pinner.Unpin()
	modified := false

	callback := func(ptr *int) {
		if ptr != nil && *ptr == 42 {
			*ptr = 100
			modified = true
		}
	}

	cbPtr := NewCallback(callback)
	idx := callbackIndex(cbPtr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = uintptr(unsafe.Pointer(original)) // first int arg

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if !modified {
		t.Error("Callback was not called or did not modify value")
	}

	if *original != 100 {
		t.Errorf("Expected original value to be 100, got %d", *original)
	}
}

// Test callback with boolean argument.
func TestCallback_BoolArg(t *testing.T) {
	var result bool
	callback := func(flag bool) {
		result = flag
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 1 // first int arg

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if !result {
		t.Error("Expected result true, got false")
	}
}

// Eight integer arguments put the bool on the stack on both amd64 and
// arm64. Only its low byte carries the value, even when the word is dirty.
func TestCallback_BoolStackArg(t *testing.T) {
	var got bool
	ptr := NewCallback(func(_, _, _, _, _, _, _, _ uintptr, flag bool) {
		got = flag
	})
	var frame [128]uintptr
	slot := callbackStackIndex(8 - callbackIntRegCount())
	for _, tc := range []struct {
		word uintptr
		want bool
	}{{0x100, false}, {0x101, true}} {
		got = !tc.want
		frame[slot] = tc.word
		callbackWrap(&callbackArgs{index: callbackIndex(ptr), args: unsafe.Pointer(&frame)})
		if got != tc.want {
			t.Errorf("stack bool from %#x = %v, want %v", tc.word, got, tc.want)
		}
	}
}

// Test callback with boolean return value.
func TestCallback_BoolReturn(t *testing.T) {
	callback := func(x int) bool {
		return x > 0
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 42 // first int arg

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	if args.result != 1 {
		t.Errorf("Expected result 1 (true), got %d", args.result)
	}

	// Test false case
	frame[callbackIntRegIndex(0)] = 0
	args.result = 0
	callbackWrap(args)

	if args.result != 0 {
		t.Errorf("Expected result 0 (false), got %d", args.result)
	}
}

// Test callback with uint types.
func TestCallback_UintTypes(t *testing.T) {
	callback := func(a uint, b uint32, c uint64) uint64 {
		return uint64(a) + uint64(b) + c
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 10 // first int arg
	frame[callbackIntRegIndex(1)] = 20 // second int arg
	frame[callbackIntRegIndex(2)] = 30 // third int arg

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	if args.result != 60 {
		t.Errorf("Expected result 60, got %d", args.result)
	}
}

// Test callback with many arguments (exceeds register count, uses stack).
func TestCallback_StackArgs(t *testing.T) {
	var frame [128]uintptr
	var ptr uintptr
	var idx uintptr
	var expected uintptr
	if runtime.GOARCH == "arm64" {
		callback := func(a, b, c, d, e, f, g, h, i int) int {
			return a + b + c + d + e + f + g + h + i
		}
		ptr = NewCallback(callback)
		idx = callbackIndex(ptr)

		for i := 0; i < 8; i++ {
			frame[callbackIntRegIndex(i)] = uintptr(i + 1)
		}
		frame[callbackStackIndex(0)] = 9
		expected = uintptr(45)
	} else {
		callback := func(a, b, c, d, e, f, g int) int {
			return a + b + c + d + e + f + g
		}
		ptr = NewCallback(callback)
		idx = callbackIndex(ptr)

		for i := 0; i < 6; i++ {
			frame[callbackIntRegIndex(i)] = uintptr(i + 1)
		}
		frame[callbackStackIndex(0)] = 7
		expected = uintptr(28)
	}

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	if args.result != expected {
		t.Errorf("Expected result %d, got %d", expected, args.result)
	}
}

// Test callback with mixed float/int stack args.
func TestCallback_StackFloatArgs(t *testing.T) {
	// Use 9 float args to force stack usage (only 8 XMM registers)
	callback := func(f1, f2, f3, f4, f5, f6, f7, f8, f9 float64) float64 {
		return f1 + f2 + f3 + f4 + f5 + f6 + f7 + f8 + f9
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	// First 8 in XMM0-7 (positions 0-7)
	for i := 0; i < 8; i++ {
		val := float64(i + 1)
		frame[i] = *(*uintptr)(unsafe.Pointer(&val))
	}
	val9 := float64(9)
	frame[callbackStackIndex(0)] = *(*uintptr)(unsafe.Pointer(&val9))

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	callbackWrap(args)

	// Sum = 1+2+3+4+5+6+7+8+9 = 45
	resultF64 := *(*float64)(unsafe.Pointer(&args.result))
	expected := 45.0

	if resultF64 < expected-0.001 || resultF64 > expected+0.001 {
		t.Errorf("Expected result ~%.2f, got %.2f", expected, resultF64)
	}
}

// Test multiple callback registrations.
func TestCallback_MultipleRegistrations(t *testing.T) {
	const numCallbacks = 10

	callbacks := make([]uintptr, numCallbacks)
	results := make([]int, numCallbacks)

	// Register multiple callbacks
	for i := 0; i < numCallbacks; i++ {
		idx := i // Capture loop variable
		callback := func(x int) int {
			results[idx] = x * idx
			return x * idx
		}
		callbacks[i] = NewCallback(callback)
	}

	// Verify all callbacks are unique
	seen := make(map[uintptr]bool)
	for i, ptr := range callbacks {
		if seen[ptr] {
			t.Errorf("Callback %d has duplicate pointer", i)
		}
		seen[ptr] = true
	}

	// Invoke each callback
	for i, ptr := range callbacks {
		idx := callbackIndex(ptr)

		var frame [128]uintptr
		frame[callbackIntRegIndex(0)] = 10 // first int arg

		args := &callbackArgs{
			index:  idx,
			args:   unsafe.Pointer(&frame),
			result: 0,
		}

		callbackWrap(args)

		expected := uintptr(10 * i)
		if args.result != expected {
			t.Errorf("Callback %d: expected result %d, got %d", i, expected, args.result)
		}
	}
}

// Test callback limit enforcement.
func TestCallback_LimitEnforcement(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping limit test in short mode")
	}

	// Save initial callback count
	callbacks.mu.Lock()
	initialCount := callbacks.count
	callbacks.mu.Unlock()

	// Check if we're close to limit already
	if initialCount >= maxCallbacks-10 {
		t.Skip("Callback registry too full for limit test")
	}

	// Test panic on exact limit
	// We won't fill up to limit in test as it's expensive and interferes with other tests
	// Instead, simulate limit condition
	callbacks.mu.Lock()
	savedCount := callbacks.count
	callbacks.count = maxCallbacks // Temporarily set to max
	callbacks.mu.Unlock()

	defer func() {
		// Restore count after test
		callbacks.mu.Lock()
		callbacks.count = savedCount
		callbacks.mu.Unlock()
	}()

	// Next registration should panic
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic when exceeding callback limit")
		} else if r != "ffi: callback limit reached (2000 callbacks maximum)" {
			t.Errorf("Wrong panic message: %v", r)
		}
	}()

	callback := func(x int) int {
		return x
	}
	NewCallback(callback)
}

// Test thread safety of callback registration.
func TestCallback_ThreadSafety(t *testing.T) {
	const numGoroutines = 10
	const callbacksPerGoroutine = 5

	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	// Save initial count
	callbacks.mu.Lock()
	initialCount := callbacks.count
	callbacks.mu.Unlock()

	// Register callbacks concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(goroutineID int) {
			defer wg.Done()

			for j := 0; j < callbacksPerGoroutine; j++ {
				id := goroutineID*callbacksPerGoroutine + j
				callback := func(x int) int {
					return x + id
				}
				ptr := NewCallback(callback)

				if ptr == 0 {
					t.Errorf("Goroutine %d: NewCallback returned nil", goroutineID)
				}
			}
		}(i)
	}

	wg.Wait()

	// Verify correct number of callbacks registered
	callbacks.mu.Lock()
	finalCount := callbacks.count
	callbacks.mu.Unlock()

	expected := initialCount + (numGoroutines * callbacksPerGoroutine)
	if finalCount != expected {
		t.Errorf("Expected %d callbacks, got %d", expected, finalCount)
	}
}

// Test panic on nil callback.
func TestCallback_NilPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for nil callback")
		} else if r != "ffi: callback function must not be nil" {
			t.Errorf("Wrong panic message: %v", r)
		}
	}()

	NewCallback(nil)
}

// Test panic on non-function callback.
func TestCallback_NonFunctionPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for non-function callback")
		} else if r != "ffi: callback must be a function" {
			t.Errorf("Wrong panic message: %v", r)
		}
	}()

	NewCallback(42)
}

// Test panic on invalid argument type.
func TestCallback_InvalidArgType(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for invalid argument type")
		}
	}()

	callback := func(s string) {} // string not supported
	NewCallback(callback)
}

// Test panic on invalid return type.
func TestCallback_InvalidReturnType(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for invalid return type")
		}
	}()

	callback := func() string { return "" } // string not supported
	NewCallback(callback)
}

// Test panic on multiple return values.
func TestCallback_MultipleReturnsPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Expected panic for multiple return values")
		} else if r != "ffi: callbacks can only return zero or one value" {
			t.Errorf("Wrong panic message: %v", r)
		}
	}()

	callback := func() (int, int) { return 1, 2 }
	NewCallback(callback)
}

// Test memory safety: ensure callbacks aren't garbage collected.
func TestCallback_NoGarbageCollection(t *testing.T) {
	var result int
	callback := func(x int) {
		result = x
	}

	ptr := NewCallback(callback)

	// Force garbage collection
	runtime.GC()
	runtime.GC()

	// Callback should still be callable
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 99

	args := &callbackArgs{
		index: idx,
		args:  unsafe.Pointer(&frame),
	}

	callbackWrap(args)

	if result != 99 {
		t.Errorf("Expected result 99 after GC, got %d", result)
	}
}

// newCallbackBenchBase is the registry count before the first run of
// BenchmarkNewCallback. The benchmark function runs several times (once per
// b.N probe and once per -count), and the registry never shrinks, so a count
// captured on each run can already be maxCallbacks; resetting to it then
// panics on the next registration.
var newCallbackBenchBase = sync.OnceValue(func() int {
	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()
	return callbacks.count
})

// Benchmark callback registration.
func BenchmarkNewCallback(b *testing.B) {
	callback := func(x int) int {
		return x * 2
	}

	base := newCallbackBenchBase()
	if base >= maxCallbacks {
		b.Skip("callback registry already full")
	}
	// Give the slots back, so a later benchmark or test can register
	// callbacks even when this run ended with the registry full.
	//
	// Rewinding the count cannot hand out a slot that is still live: every
	// slot at or above base was filled by this benchmark, with a closure
	// whose trampoline address was never given to C. go test runs all tests
	// before any benchmark and runs benchmarks one at a time, so nothing else
	// registers a callback between base being captured and this rewind.
	b.Cleanup(func() {
		callbacks.mu.Lock()
		callbacks.count = base
		callbacks.mu.Unlock()
	})

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		// Reuse the slots this benchmark owns once the registry is full.
		callbacks.mu.Lock()
		if callbacks.count >= maxCallbacks {
			callbacks.count = base
		}
		callbacks.mu.Unlock()

		NewCallback(callback)
	}
}

// Benchmark callback invocation.
func BenchmarkCallbackInvoke(b *testing.B) {
	callback := func(a int, b int) int {
		return a + b
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	frame[callbackIntRegIndex(0)] = 10
	frame[callbackIntRegIndex(1)] = 20

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		callbackWrap(args)
	}
}

// Benchmark callback with float arguments.
func BenchmarkCallbackFloat(b *testing.B) {
	callback := func(a float64, b float64) float64 {
		return a * b
	}

	ptr := NewCallback(callback)
	idx := callbackIndex(ptr)

	var frame [128]uintptr
	f1 := 3.14
	f2 := 2.0
	frame[0] = *(*uintptr)(unsafe.Pointer(&f1))
	frame[1] = *(*uintptr)(unsafe.Pointer(&f2))

	args := &callbackArgs{
		index:  idx,
		args:   unsafe.Pointer(&frame),
		result: 0,
	}

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		callbackWrap(args)
	}
}

// growStack makes the calling goroutine's stack grow, and so move (copystack), by
// recursing with frames big enough to matter. It returns 0. The //go:noinline
// keeps every frame real so the recursion actually uses up stack.
//
//go:noinline
func growStack(n int) int {
	if n == 0 {
		return 0
	}
	var pad [4096]byte
	pad[0] = byte(n)
	pad[len(pad)-1] = byte(n)
	return int(pad[0]) - int(pad[len(pad)-1]) + growStack(n-1)
}

// TestCallbackGrowStack guards against a callback from C into Go losing its
// argument or return value when the goroutine stack moves during the call.
//
// CallNFloat builds the argument and return block, and syscallN (on g0) writes
// the C return value back into it after the call. If that block sits on the
// goroutine stack and the callback grows the stack, the stack moves and
// syscallN's write lands at the old, pre-move address, so the return value is
// lost.
//
// The test makes this deterministic instead of relying on process-global warmup
// state. It runs on a fresh goroutine with a small starting stack and forces a
// large stack growth from inside the callback, right while syscallN is holding
// the pre-move address. growStack adds 0, so passing arg=42 must yield 42 back.
func TestCallbackGrowStack(t *testing.T) {
	u := types.UInt64TypeDescriptor
	var cif types.CallInterface
	if err := PrepareCallInterface(&cif, types.DefaultCall, u, []*types.TypeDescriptor{u}); err != nil {
		t.Fatal(err)
	}
	cb := NewCallback(func(arg uintptr) uintptr {
		// About 2 MiB of stack growth, enough to force a copystack mid-call.
		// growStack returns 0.
		return arg + uintptr(growStack(512))
	})

	done := make(chan uintptr, 1)
	go func() {
		arg, ret := uintptr(42), uintptr(0)
		// cb is the trampoline's code address as a uintptr. Reinterpret its bits as
		// an unsafe.Pointer rather than converting directly: a direct unsafe.Pointer(cb)
		// trips vet's unsafeptr guard against conversions that hide a heap address from
		// the GC, and the trampoline is code that is never GC-managed and never moved.
		fn := *(*unsafe.Pointer)(unsafe.Pointer(&cb))
		if _, err := CallFunction(&cif, fn, unsafe.Pointer(&ret), []unsafe.Pointer{unsafe.Pointer(&arg)}); err != nil {
			t.Error(err)
			done <- ^uintptr(0)
			return
		}
		done <- ret
	}()

	if got := <-done; got != 42 {
		t.Fatalf("callback returned %d, want 42 (argument or return value lost when the stack moved during the call)", got)
	}
}

//go:build (linux || darwin || freebsd || netbsd) && amd64

// Callback support (Unix amd64): Go function registration as C callbacks using
// pre-compiled assembly trampolines. Not a package comment — the package
// documentation lives in ffi.go.

package ffi

import (
	"math"
	"reflect"
	"strconv"
	"structs"
	"sync"
	"sync/atomic"
	"unsafe"

	archamd64 "github.com/go-webgpu/goffi/internal/arch/amd64"
)

// maxCallbacks is the maximum number of concurrent callbacks supported.
// This limit is determined by the number of trampoline entries in callback_amd64.s.
const maxCallbacks = 2000

// callbacks holds the global callback registry.
// The registry is thread-safe and stores all registered Go functions that can be
// called from C code. Functions are stored as reflect.Value to enable dynamic
// invocation with proper type checking and argument marshaling.
var callbacks struct {
	mu      sync.Mutex                                  // Serializes registration; protects count
	entries [maxCallbacks]atomic.Pointer[callbackEntry] // Published once per index, read lock-free
	count   int                                         // Number of active callbacks
}

// callbackEntry is everything callbackWrap needs for one registered callback,
// computed once by NewCallback so an invocation does no reflect.Type walking
// and takes no lock.
type callbackEntry struct {
	fn         reflect.Value
	fast       fastPathFunc // direct call for a fast-path signature, else nil
	stackWords int          // stack words of the arguments
	params     []callbackParam
}

// callbackParam is one parameter's type and its place in the argument block.
type callbackParam struct {
	typ  reflect.Type
	kind reflect.Kind
	p    callbackPlacement
}

// callbackArgs represents the argument block passed from assembly to callbackWrap.
// This structure matches the memory layout created by the assembly trampoline code.
// The assembly code saves all CPU registers (both integer and SSE) into a contiguous
// memory block following this structure.
type callbackArgs struct {
	_      structs.HostLayout
	index  uintptr        // Callback index (0-1999)
	args   unsafe.Pointer // Pointer to register/stack argument block
	result uintptr        // Return value from Go callback, see callbackWrap
}

// NewCallback registers a Go function as a C callback and returns a function pointer.
// The returned uintptr can be passed to C code as a callback function pointer.
//
// Requirements:
//   - fn must be a function (not nil)
//   - fn can have multiple arguments of basic types (int, float, pointer, etc.)
//   - fn can return at most one value of basic type. A returned pointer must
//     not refer to Go memory C keeps after the callback returns, unless it is
//     pinned (runtime.Pinner): the garbage collector does not see C's copy
//   - Complex types (string, slice, map, chan, interface) are not supported
//     as arguments. Struct arguments (amd64 Unix) may hold strings (C
//     {pointer, length} shapes) and slices ({pointer, length, capacity}), but
//     not interface, map, chan, func, complex64 or complex128 fields. A packed
//     C struct with a misaligned member must be taken by pointer: C passes it
//     in memory, and nothing in the Go type says so
//   - Maximum 2000 callbacks can be registered (program lifetime limit)
//
// Memory Management:
//   - Callbacks are never freed (stored in global registry)
//   - This prevents GC from collecting callback data while C code uses it
//   - For applications with dynamic callback creation, consider callback pools
//
// Usage Example:
//
//	func myCallback(x int, y float64) int {
//	    return x + int(y)
//	}
//
//	callbackPtr := ffi.NewCallback(myCallback)
//	// Pass callbackPtr to C code as function pointer
//
// Using unsafe.Pointer is necessary here as we're creating a function pointer
// that C code can call. The pointer is obtained from the assembly trampoline table
// and is guaranteed to be valid for the program lifetime.
func NewCallback(fn any) uintptr {
	return newCallback(fn, true)
}

// newCallback is NewCallback; with fast false the callback takes the reflect
// path even when its signature has a fast path (the tests compare the two).
func newCallback(fn any, fast bool) uintptr {
	if fn == nil {
		panic("ffi: callback function must not be nil")
	}

	val := reflect.ValueOf(fn)
	if val.Kind() != reflect.Func {
		panic("ffi: callback must be a function")
	}

	// Validate function signature
	typ := val.Type()
	stackWords := validateCallbackSignature(typ)

	// Register callback in global registry
	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()

	if callbacks.count >= maxCallbacks {
		panic("ffi: callback limit reached (2000 callbacks maximum)")
	}

	e := &callbackEntry{fn: val, stackWords: stackWords, params: make([]callbackParam, typ.NumIn())}
	var alloc archamd64.SysVAllocator
	for i := range e.params {
		t := typ.In(i)
		e.params[i] = callbackParam{typ: t, kind: t.Kind(), p: placeCallbackArg(&alloc, t)}
	}
	if fast && fastPlacementMatches(e.params) {
		e.fast = newFastCallback(fn, val)
	}

	idx := callbacks.count
	callbacks.entries[idx].Store(e)
	callbacks.count++

	// Return address to corresponding trampoline entry
	return trampolineEntryAddr(idx)
}

// validateCallbackSignature checks if a function type is valid for callbacks.
// This function enforces the constraints required by the FFI calling convention.
// It returns how many stack words the arguments occupy.
func validateCallbackSignature(typ reflect.Type) int {
	// Validate input arguments
	numIn := typ.NumIn()
	for i := 0; i < numIn; i++ {
		argType := typ.In(i)
		switch argType.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Uintptr, reflect.Float32, reflect.Float64,
			reflect.Pointer, reflect.UnsafePointer, reflect.Bool:
			// Valid types
		case reflect.Struct:
			checkCallbackStructArg(argType)
		default:
			panic("ffi: unsupported callback argument type: " + argType.Kind().String())
		}
	}

	// Validate return value
	numOut := typ.NumOut()
	switch numOut {
	case 0:
		// Void return is valid
	case 1:
		retType := typ.Out(0)
		switch retType.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Uintptr, reflect.Float32, reflect.Float64,
			reflect.Pointer, reflect.UnsafePointer, reflect.Bool:
			// Valid return types
		default:
			panic("ffi: unsupported callback return type: " + retType.Kind().String())
		}
	default:
		panic("ffi: callbacks can only return zero or one value")
	}

	words := callbackStackWords(typ)
	if words > callbackMaxStackWords {
		panic("ffi: callback arguments need " + strconv.Itoa(words) + " stack words, at most " +
			strconv.Itoa(callbackMaxStackWords) + " are supported")
	}
	return words
}

// trampolineEntryAddr calculates the address of a specific trampoline entry.
// Each trampoline entry is 16 bytes on AMD64 (MOVL $index, R11; JMP; padding).
// The calculation is: base_address + (index * entry_size).
//
// This function is called by NewCallback to get the C-callable function pointer
// for a registered Go callback.
func trampolineEntryAddr(i int) uintptr {
	const entrySize = 16 // AMD64: MOVL $index, R11 (6) + JMP rel32 (5) + padding
	return trampolineBaseAddr + uintptr(i*entrySize)
}

// callbackWrap_call allows the calling of the ABIInternal wrapper
// which is required for runtime.cgocallback without the <ABIInternal>
// tag which is only allowed in the runtime.
// This closure is used inside callback_amd64.s to pass to crosscall2.
var callbackWrap_call = callbackWrap

// callbackWrap is called from assembly via crosscall2 to invoke the actual Go callback.
// This function handles:
//   - Looking up the callback function by index
//   - Marshaling C arguments to Go values using reflection
//   - Calling the Go function
//   - Marshaling the return value back to C format
//
// The assembly dispatcher (callback_amd64.s) routes through crosscall2 →
// runtime·load_g → runtime·cgocallback, which properly handles callbacks from
// both Go-managed threads and C-library-created threads (e.g. Metal's
// addCompletedHandler: dispatching on internal C threads).
//
// The assembly trampoline has already saved all CPU registers into a contiguous
// memory block pointed to by a.args. The memory layout follows the System V AMD64 ABI:
//   - Floats: XMM0-XMM7 (8 registers, 64 bytes); a float32 is the low 32 bits
//   - Integers: RDI, RSI, RDX, RCX, R8, R9 (6 registers, 48 bytes)
//   - Stack arguments follow in memory, one 8-byte slot per scalar
//
// The return value is stored in a.result in its native register representation
// (integers and pointers as is, float32 as math.Float32bits zero-extended,
// float64 as math.Float64bits). The dispatcher loads a.result into both RAX and
// XMM0; the register the caller does not read for the declared return type is
// caller-saved, so writing both is ABI-neutral.
//
// This function uses reflection to dynamically convert the register values into
// properly-typed Go values, which adds some overhead but provides type safety.
func callbackWrap(a *callbackArgs) {
	// NewCallback published the entry before handing out the trampoline
	// address, so an atomic load (a plain MOV on amd64) is enough;
	// invocations take no lock.
	e := callbacks.entries[a.index].Load()
	if e.fast != nil {
		e.fast(a)
		return
	}
	fn := e.fn

	// Argument block layout (System V AMD64 ABI):
	// [XMM0-7: 64 bytes][RDI,RSI,RDX,RCX,R8,R9: 48 bytes][stack args...]
	// Arguments are assigned registers and stack words by the same allocator
	// the call path uses (internal/arch/amd64/layout_sysv.go), so an argument
	// that does not fit in the registers left is read from the stack whole.
	// The frame covers exactly the stack words the signature declares
	// (counted by validateCallbackSignature), which the C caller wrote.
	frame := unsafe.Slice((*uintptr)(a.args), callbackStackBase+e.stackWords)

	// Build argument slice for reflection Call. reflect.Value.Call does not
	// retain in, so a fixed array keeps it off the heap for common arities.
	var argsBuf [8]reflect.Value
	var args []reflect.Value
	if len(e.params) <= len(argsBuf) {
		args = argsBuf[:len(e.params)]
	} else {
		args = make([]reflect.Value, len(e.params))
	}

	for i := range e.params {
		ca := &e.params[i]
		argType := ca.typ
		p := ca.p
		// slot is the scalar argument's register or stack word. A float
		// occupies the low 32 bits (both in XMMn and in its 8-byte stack
		// slot), a double all 64; narrow integers their low bytes.
		slot := &frame[p.idx[0]]
		if p.onStack {
			slot = &frame[p.first]
		}
		var val reflect.Value

		switch ca.kind {
		case reflect.Bool:
			// A C _Bool is one byte (bit 0 the value, bits 1-7 zero); the rest
			// of its register or stack word is unspecified (psABI §3.2.3).
			val = reflect.New(argType).Elem()
			val.SetBool(*(*uint8)(unsafe.Pointer(slot)) != 0)

		case reflect.Pointer:
			// Double-indirection: reinterpret uintptr bits as pointer without
			// triggering checkptr arithmetic check (go.dev/issue/58625).
			val = reflect.NewAt(argType.Elem(), *(*unsafe.Pointer)(unsafe.Pointer(slot)))

		case reflect.UnsafePointer:
			val = reflect.ValueOf(*(*unsafe.Pointer)(unsafe.Pointer(slot))).Convert(argType) // named unsafe.Pointer types too

		case reflect.Struct:
			// The struct's bytes as whole words: from its registers, one per
			// eightbyte, when they fit, otherwise from its stack words.
			sz := argType.Size()
			words := make([]uintptr, (sz+7)/8)
			if p.onStack {
				copy(words, frame[p.first:p.first+len(words)])
			} else {
				for k := range p.n {
					words[k] = frame[p.idx[k]]
				}
			}
			val = reflect.New(argType)
			if sz > 0 {
				copy(unsafe.Slice((*byte)(val.UnsafePointer()), sz),
					unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(words))), sz))
			}
			val = val.Elem()

		default:
			// Integers, float32 and float64 (named types included): view the
			// value in place, in the low bytes of its word (little-endian),
			// with no boxing. The block outlives the call: reflect copies
			// the value into the callee's frame. float32 is reinterpreted
			// from its low 32 bits, never converted from a double.
			val = reflect.NewAt(argType, unsafe.Pointer(slot)).Elem()
		}

		args[i] = val
	}

	// Call the Go function
	results := fn.Call(args)

	// Marshal return value if present
	if len(results) > 0 {
		ret := results[0]
		switch ret.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			a.result = uintptr(ret.Int())
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			a.result = uintptr(ret.Uint())
		case reflect.Bool:
			if ret.Bool() {
				a.result = 1
			} else {
				a.result = 0
			}
		case reflect.Pointer, reflect.UnsafePointer:
			a.result = ret.Pointer()
		case reflect.Float32:
			// Single precision in the low 32 bits, upper bits zero. The
			// dispatcher copies result into both RAX and XMM0, so a float
			// return reaches the caller in XMM0[31:0] (SysV psABI §3.2.3;
			// same as libffi's UNIX64_RET_XMM32, movd into %xmm0).
			a.result = uintptr(math.Float32bits(float32(ret.Float())))
		case reflect.Float64:
			a.result = uintptr(math.Float64bits(ret.Float()))
		}
	}
}

// trampolineBaseAddr is the address of the callback assembly trampoline table.
// This variable is linked to the callbackTrampoline symbol defined in callback_amd64.s.
// Using //go:linkname allows us to access the assembly symbol from Go code.
//
//go:linkname _callbackTrampoline github.com/go-webgpu/goffi/ffi.callbackTrampoline
var _callbackTrampoline byte
var trampolineBaseAddr = uintptr(unsafe.Pointer(&_callbackTrampoline))

// Layout of the callback argument block (callback_amd64.s): XMM0-XMM7, then
// RDI, RSI, RDX, RCX, R8, R9, then the caller's stack arguments.
const (
	callbackSSERegs   = 8                   // XMM0-XMM7
	callbackStackBase = callbackSSERegs + 6 // first stack word
	// callbackMaxStackWords bounds the stack words a callback reads, as
	// MaxStackBytes bounds them for a call. They lie in the C caller's frame,
	// above the trampoline's saved registers; the C caller wrote every one
	// the signature declares.
	callbackMaxStackWords = archamd64.MaxStackBytes / 8
)

// fastPlacementMatches reports whether every argument is where the fast paths
// (callback_fastpath.go) read it: float argument j in frame word j, integer
// argument i in frame word fastInt0+i, within fastFrame. The fast-path
// signatures all are; checking it against the allocator's answer keeps the
// two from drifting apart.
func fastPlacementMatches(params []callbackParam) bool {
	var ints, floats int
	for i := range params {
		p := &params[i].p
		got, want := p.idx[0], 0
		if p.onStack {
			got = p.first
		}
		switch params[i].kind {
		case reflect.Struct:
			return false
		case reflect.Float32, reflect.Float64:
			want = floats
			floats++
		default:
			want = fastInt0 + ints
			ints++
		}
		if got != want || got >= len(fastFrame{}) {
			return false
		}
	}
	return true
}

// callbackStructClasses classifies a struct argument like the call path does
// (internal/arch/amd64/layout_sysv.go): n eightbytes of the given classes, or
// memory for a struct over 16 bytes.
func callbackStructClasses(t reflect.Type) (sse [2]bool, n int, memory bool) {
	sz := t.Size()
	if sz > 16 {
		return sse, 0, true
	}
	n = int((sz + 7) / 8)
	for i := range n {
		start := uintptr(i) * 8
		sse[i] = classifyEightbyte(t, start, min(start+8, sz))
	}
	return sse, n, false
}

// countClasses returns how many of the first n eightbytes are INTEGER and SSE.
func countClasses(sse [2]bool, n int) (ngpr, nsse int) {
	for i := range n {
		if sse[i] {
			nsse++
		} else {
			ngpr++
		}
	}
	return ngpr, nsse
}

// classifyEightbyte reports whether the eightbyte [startOff, endOff) of a
// struct is SSE class: every scalar field that starts in it, at any nesting
// depth, is float32 or float64 (psABI §3.2.3: the classes of the fields in an
// eightbyte are merged and INTEGER wins). An eightbyte with no field is not SSE.
func classifyEightbyte(structType reflect.Type, startOff, endOff uintptr) bool {
	hasField, allFloat := false, true
	walkScalarFields(structType, 0, func(off uintptr, k reflect.Kind) bool {
		if off < startOff || off >= endOff {
			return true
		}
		hasField = true
		if k != reflect.Float32 && k != reflect.Float64 {
			allFloat = false
			return false
		}
		return true
	})
	return hasField && allFloat
}

// walkScalarFields calls fn with the offset (from base) and kind of every
// non-struct field of t, nested structs and arrays included, until fn returns
// false. It returns false when fn stopped the walk.
func walkScalarFields(t reflect.Type, base uintptr, fn func(off uintptr, k reflect.Kind) bool) bool {
	switch t.Kind() {
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if !walkScalarFields(f.Type, base+f.Offset, fn) {
				return false
			}
		}
		return true
	case reflect.Array:
		elem := t.Elem()
		for i := range t.Len() {
			if !walkScalarFields(elem, base+uintptr(i)*elem.Size(), fn) {
				return false
			}
		}
		return true
	default:
		return fn(base, t.Kind())
	}
}

// callbackPlacement says where one callback argument is in the argument
// block: the frame index of each eightbyte in a register, or the frame index
// of its first stack word.
type callbackPlacement struct {
	n       int    // eightbytes in registers
	idx     [2]int // frame index of each eightbyte in a register
	onStack bool
	first   int // frame index of the first stack word when onStack
}

// placeCallbackArg assigns the next argument, of type t, its registers or
// stack words with the System V rules of the call path
// (internal/arch/amd64/layout_sysv.go).
func placeCallbackArg(alloc *archamd64.SysVAllocator, t reflect.Type) callbackPlacement {
	var (
		sse    [2]bool
		n      = 1
		memory bool
		size   uintptr = 8
		align  uintptr = 8
	)
	switch t.Kind() {
	case reflect.Float32, reflect.Float64:
		sse[0] = true
	case reflect.Struct:
		sse, n, memory = callbackStructClasses(t)
		size, align = t.Size(), uintptr(t.Align())
	}

	var p callbackPlacement
	if ngpr, nsse := countClasses(sse, n); !memory && alloc.Fits(ngpr, nsse) {
		p.n = n
		for k := range n {
			if sse[k] {
				p.idx[k] = alloc.SSE()
			} else {
				p.idx[k] = callbackSSERegs + alloc.GPR()
			}
		}
		return p
	}
	if size > 0 {
		p.onStack = true
		p.first = callbackStackBase + alloc.Stack(size, align)
	}
	return p
}

// callbackStackWords returns how many stack words the arguments of a callback
// of type typ occupy.
func callbackStackWords(typ reflect.Type) int {
	var alloc archamd64.SysVAllocator
	for i := range typ.NumIn() {
		placeCallbackArg(&alloc, typ.In(i))
	}
	return int(alloc.StackBytes() / 8)
}

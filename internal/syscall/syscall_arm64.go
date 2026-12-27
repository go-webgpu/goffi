//go:build (linux || darwin || windows || freebsd || netbsd) && arm64

// AAPCS64 ABI syscall implementation (Linux, macOS, Windows, FreeBSD on ARM64)
// ARM64 Procedure Call Standard - identical across all platforms.
package syscall

import (
	"structs"
	"sync"
	"unsafe"
)

//go:linkname runtime_cgocall runtime.cgocall
func runtime_cgocall(fn uintptr, arg unsafe.Pointer) int32

// syscallArgsPool recycles the per-call argument/return block. The block must
// live in non-moving memory (see callNFloat): pooling keeps it heap-resident and
// reused, so a warmed block whose word capacity covers the call costs no
// per-call allocation. A block the pool makes anew carries smallStackWords
// stack words, so refilling the pool after a collection emptied it is one
// allocation, made inside the pool. A call that needs more words than the
// block currently holds allocates a fresh words slice; the block retains that
// slice for reuse.
var syscallArgsPool = sync.Pool{New: func() any {
	a := new(syscallArgs)
	a.words = a.small[:0]
	return a
}}

// smallStackWords is how many stack words the block itself holds.
const smallStackWords = 16

// syscallArgs is the block syscallN reads its arguments from and writes the
// results to. AAPCS64 uses X0-X7 and D0-D7 for arguments; the rest go on the
// stack. syscall_arm64.s reads the fields through go_asm.h, so their offsets
// are the compiler's.
//
// f1-f8 and fr1-fr4 are raw bit patterns. For float32 values, the lower 32
// bits contain the float32 representation (upper 32 bits are ignored).
type syscallArgs struct {
	_                              structs.HostLayout
	fn                             uintptr
	a1, a2, a3, a4, a5, a6, a7, a8 uintptr // X0-X7
	stack                          uintptr // address of the first stack word
	nstack                         uintptr // number of 8-byte stack words
	f1, f2, f3, f4, f5, f6, f7, f8 uintptr // D0-D7 arguments
	r1, r2                         uintptr // X0-X1 integer returns
	fr1, fr2, fr3, fr4             uintptr // D0-D3 float returns for HFA
	r8                             uintptr // X8 - large struct return pointer
	errno                          uintptr // captured C errno
	errnoFn                        uintptr // address of __errno_location/__error; 0 = skip
	// words backs stack: the stack arguments are copied here, into the pooled
	// block, so the caller's slice can live on the goroutine stack. It is
	// small until a call needs more. Neither is part of the layout syscallN
	// sees.
	words []uintptr
	small [smallStackWords]uintptr
}

// syscallN is implemented in syscall_unix_arm64.s
//
//nolint:unused // Called from assembly
func syscallN(args unsafe.Pointer)

// syscallNABI0 is the ABI0 entry point for syscallN
var syscallNABI0 uintptr

// Call8Float calls a C function with up to 8 integer arguments and 8 float
// arguments and no stack arguments.
func Call8Float(fn uintptr, gpr [8]uintptr, fpr [8]uint64, r8 uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64) {
	r1, r2, fret, _ = CallNFloatErrno(fn, gpr, fpr, nil, r8, 0)
	return
}

// CallNFloat calls a C function with 8 GP and 8 FP register arguments,
// len(stack) 8-byte stack words and an X8 sret pointer.
func CallNFloat(fn uintptr, gpr [8]uintptr, fpr [8]uint64, stack []uintptr, r8 uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64) {
	r1, r2, fret, _ = CallNFloatErrno(fn, gpr, fpr, stack, r8, 0)
	return
}

// CallNFloatErrno is like CallNFloat but also captures the C errno value set
// by the called function. The errno function address (errnoFn) must be the
// address of __errno_location (Linux/FreeBSD) or __error (macOS), obtained
// from ErrnoFnAddr(). When errnoFn is 0, errno capture is skipped and the
// returned errno value is always 0.
//
// stack holds the stack words in order: stack[0] is at the stack pointer at
// the call. syscallN reserves exactly this many words on the system stack, so
// the caller bounds len(stack).
//
// The errno is read inside the assembly trampoline immediately after the C
// function returns, before the Go runtime can migrate the goroutine to a
// different OS thread. This is the only safe window for errno capture.
func CallNFloatErrno(fn uintptr, gpr [8]uintptr, fpr [8]uint64, stack []uintptr, r8 uintptr, errnoFn uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64, cerrno uintptr) {
	// args holds both the call arguments and the C function's return values.
	// syscallN runs on g0 and writes the return values back into args after the
	// call returns. That call can run a callback that re-enters Go and grows this
	// goroutine's stack, which moves it. If args lived on the stack it would move
	// too, syscallN's write would land at the old address, and the first such call
	// would lose its return value. So args has to live in non-moving memory: we
	// take it from the heap-backed pool. The heap does not move on today's Go
	// (non-compacting GC, confirmed through Go 1.27). If a compacting GC ever
	// lands, add runtime.Pinner here.
	args := syscallArgsPool.Get().(*syscallArgs)
	defer syscallArgsPool.Put(args)

	words := args.words
	if cap(words) < len(stack) {
		words = make([]uintptr, len(stack))
	}
	words = words[:len(stack)]

	*args = syscallArgs{
		fn: fn,
		a1: gpr[0], a2: gpr[1], a3: gpr[2], a4: gpr[3],
		a5: gpr[4], a6: gpr[5], a7: gpr[6], a8: gpr[7],
		nstack:  uintptr(len(words)),
		f1:      uintptr(fpr[0]),
		f2:      uintptr(fpr[1]),
		f3:      uintptr(fpr[2]),
		f4:      uintptr(fpr[3]),
		f5:      uintptr(fpr[4]),
		f6:      uintptr(fpr[5]),
		f7:      uintptr(fpr[6]),
		f8:      uintptr(fpr[7]),
		r8:      r8,
		errnoFn: errnoFn,
		words:   words,
	}
	// After the assignment, which zeroes small: words may be small.
	copy(words, stack)
	if len(words) > 0 {
		// The address of heap memory that args.words keeps alive and that the
		// GC does not move; syscallN copies the words before the C call.
		args.stack = uintptr(unsafe.Pointer(unsafe.SliceData(words)))
	}

	runtime_cgocall(syscallNABI0, unsafe.Pointer(args))

	r1 = args.r1
	r2 = args.r2
	fret[0] = uint64(args.fr1)
	fret[1] = uint64(args.fr2)
	fret[2] = uint64(args.fr3)
	fret[3] = uint64(args.fr4)
	cerrno = args.errno
	return
}

// Block is the trampoline's argument block, for a caller that places the
// arguments in it directly rather than through CallNFloatErrno.
type Block = syscallArgs

// GetBlock takes a block from the pool.
func GetBlock() *Block { return syscallArgsPool.Get().(*syscallArgs) }

// PutBlock returns a block to the pool.
func PutBlock(a *Block) { syscallArgsPool.Put(a) }

// GPR is the block's integer argument registers, X0 to X7.
func (a *Block) GPR() *[8]uintptr { return (*[8]uintptr)(unsafe.Pointer(&a.a1)) }

// FPR is the block's vector argument registers, D0 to D7, as bits.
func (a *Block) FPR() *[8]uintptr { return (*[8]uintptr)(unsafe.Pointer(&a.f1)) }

// Stack is the block's stack words.
func (a *Block) Stack() *[7]uintptr { return (*[7]uintptr)(unsafe.Pointer(&a.a9)) }

// Call calls fn with the block's arguments and X8 set to r8, and returns
// X0, X1, the bits of D0 to D3, and errno as errnoFn reads it.
func (a *Block) Call(fn, r8, errnoFn uintptr) (r1, r2 uintptr, fret [4]uint64, cerrno uintptr) {
	a.fn, a.r8, a.errnoFn = fn, r8, errnoFn
	runtime_cgocall(syscallNABI0, unsafe.Pointer(a))
	return a.r1, a.r2, [4]uint64{uint64(a.fr1), uint64(a.fr2), uint64(a.fr3), uint64(a.fr4)}, a.errno
}

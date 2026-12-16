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
// reused, so the move-safe path costs no per-call allocation in steady state.
var syscallArgsPool = sync.Pool{New: func() any { return new(syscallArgs) }}

// syscallArgs matches the layout expected by syscallN assembly.
// AAPCS64 uses X0-X7 (8 GPRs) and D0-D7 (8 FPRs) for arguments.
// Args 9+ (integer) or FP overflow are placed on the stack.
//
// Layout (offsets must match assembly exactly — verified by check_arm64.go):
//
//	fn:      0
//	a1-a8:   8-64    (X0-X7 GP register arguments)
//	a9-a15:  72-120  (stack spill slots for integer args 9-15)
//	f1-f8:   128-184 (D0-D7 FP register arguments, as bit patterns)
//	r1:      192     (X0 integer return)
//	r2:      200     (X1 integer return, 9-16 byte struct returns)
//	fr1-fr4: 208-232 (D0-D3 float returns for HFA)
//	r8:      240     (X8 - large struct return pointer)
//	errno:   248     (captured C errno value; 0 if errnoFn == 0)
//	errnoFn: 256     (address of __errno_location/__error; 0 = skip errno capture)
//
// NOTE: f1-f8 and fr1-fr4 are raw bit patterns. For float32 values, the
// lower 32 bits contain the float32 representation (upper 32 bits are ignored).
type syscallArgs struct {
	_                                structs.HostLayout
	fn                               uintptr
	a1, a2, a3, a4, a5, a6, a7, a8   uintptr // X0-X7 (offsets 8-64)
	a9, a10, a11, a12, a13, a14, a15 uintptr // stack spill (offsets 72-120)
	f1, f2, f3, f4, f5, f6, f7, f8   uintptr // D0-D7 arguments (offsets 128-184)
	r1, r2                           uintptr // X0-X1 integer returns (offsets 192-200)
	fr1, fr2, fr3, fr4               uintptr // D0-D3 float returns for HFA (offsets 208-232)
	r8                               uintptr // X8 - large struct return pointer (offset 240)
	errno                            uintptr // captured C errno (offset 248)
	errnoFn                          uintptr // address of __errno_location/__error (offset 256)
}

// syscallN is implemented in syscall_unix_arm64.s
//
//nolint:unused // Called from assembly
func syscallN(args unsafe.Pointer)

// syscallNABI0 is the ABI0 entry point for syscallN
var syscallNABI0 uintptr

// Call8Float calls a C function with up to 8 integer arguments and 8 float arguments.
// This is the backward-compatible entry point; for stack spill use CallNFloat.
func Call8Float(fn uintptr, gpr [8]uintptr, fpr [8]uint64, r8 uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64) {
	var sa [7]uintptr
	return callNFloat(fn, gpr, fpr, sa, 0, r8)
}

// CallNFloat calls a C function with up to 8 GP register arguments, 8 FP register
// arguments, 7 stack-spill slots, and an X8 sret pointer.
func CallNFloat(fn uintptr, gpr [8]uintptr, fpr [8]uint64, stackArgs [7]uintptr, numStack int, r8 uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64) {
	return callNFloat(fn, gpr, fpr, stackArgs, numStack, r8)
}

func callNFloat(fn uintptr, gpr [8]uintptr, fpr [8]uint64, stackArgs [7]uintptr, numStack int, r8 uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64) {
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
	*args = syscallArgs{
		fn: fn,
		a1: gpr[0], a2: gpr[1], a3: gpr[2], a4: gpr[3],
		a5: gpr[4], a6: gpr[5], a7: gpr[6], a8: gpr[7],
		// Stack spill slots
		a9:  stackArgs[0],
		a10: stackArgs[1],
		a11: stackArgs[2],
		a12: stackArgs[3],
		a13: stackArgs[4],
		a14: stackArgs[5],
		a15: stackArgs[6],
		// FP arguments
		f1: uintptr(fpr[0]),
		f2: uintptr(fpr[1]),
		f3: uintptr(fpr[2]),
		f4: uintptr(fpr[3]),
		f5: uintptr(fpr[4]),
		f6: uintptr(fpr[5]),
		f7: uintptr(fpr[6]),
		f8: uintptr(fpr[7]),
		r8: r8, // X8 for large struct returns
	}
	_ = numStack // informational; assembly always pushes all 7 stack slots

	runtime_cgocall(syscallNABI0, unsafe.Pointer(args))

	r1 = args.r1
	r2 = args.r2
	fret[0] = uint64(args.fr1)
	fret[1] = uint64(args.fr2)
	fret[2] = uint64(args.fr3)
	fret[3] = uint64(args.fr4)
	return
}

// CallNFloatErrno is like CallNFloat but also captures the C errno value set
// by the called function. The errno function address (errnoFn) must be the
// address of __errno_location (Linux/FreeBSD) or __error (macOS), obtained
// from ErrnoFnAddr(). When errnoFn is 0, errno capture is skipped and the
// returned errno value is always 0.
//
// The errno is read inside the assembly trampoline immediately after the C
// function returns, before the Go runtime can migrate the goroutine to a
// different OS thread. This is the only safe window for errno capture.
func CallNFloatErrno(fn uintptr, gpr [8]uintptr, fpr [8]uint64, stackArgs [7]uintptr, numStack int, r8 uintptr, errnoFn uintptr) (r1 uintptr, r2 uintptr, fret [4]uint64, cerrno uintptr) {
	args := syscallArgsPool.Get().(*syscallArgs)
	defer syscallArgsPool.Put(args)
	*args = syscallArgs{
		fn: fn,
		a1: gpr[0], a2: gpr[1], a3: gpr[2], a4: gpr[3],
		a5: gpr[4], a6: gpr[5], a7: gpr[6], a8: gpr[7],
		a9:      stackArgs[0],
		a10:     stackArgs[1],
		a11:     stackArgs[2],
		a12:     stackArgs[3],
		a13:     stackArgs[4],
		a14:     stackArgs[5],
		a15:     stackArgs[6],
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
	}
	_ = numStack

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

# Call bridges (`-tags goffi_jit`)

A call bridge is machine code compiled for one call signature. It loads each
argument from `avalue` straight into its register or stack slot, calls the C
function, stores the result and captures errno. It skips the generic call
path's argument packing and its per-call checks, which is most of goffi's
own cost on a scalar call.

Bridges are opt-in twice over:

- They are compiled only with `-tags goffi_jit`. A default build contains no
  bridge code and never maps executable memory: goffi is embedded in other
  programs, and those run under EDR and antivirus products and under the
  macOS hardened runtime. CI checks that `ffi` does not depend on
  `internal/jit` in a default build.
- Within that build, a call opts in by going through `ffi.PreparedCall`.
  `CallFunction` and `CallFunctionContext` never use a bridge.

```go
var cif types.CallInterface
ffi.PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor, argTypes)
draw, err := ffi.NewPreparedCall(&cif) // compiles the bridge, if any
...
errno, err := draw.Call(fn, nil, avalue) // per frame, per draw
```

`PreparedCall` exists in every build. Without the tag, and for any call a
bridge cannot make, `Call` takes `CallFunction`'s path. The result, errno and
errors are the same either way. `GOFFI_JIT=0` in the environment turns bridges
off at run time.

## What gets a bridge

| | linux | darwin | windows | freebsd, netbsd, android, ios |
|---|---|---|---|---|
| amd64 | yes | yes | yes | no |
| arm64 | yes | yes | no | no |

A signature gets a bridge when every argument and the result are scalars:
integers of any width, `float`, `double`, pointers, or a void result. That
includes variadic calls. Struct arguments and results, and argument lists past
the generic path's stack limits, keep the generic path, as does any platform
marked "no" above.

## Measured gain

The workload is a wgpu frame loop on Vulkan (Linux amd64, NVIDIA RTX 3050 Ti
Laptop, driver 550.163.01): N × (`vkCmdSetScissor` + `vkCmdDraw`) in one
render pass, then submit. Two goffi calls per draw, 300 frames, medians of 5
alternating runs. `stock` is wgpu as released, on #119's generic path. In the
other two builds only those two per-draw calls go through `PreparedCall`.

| draws | stock CPU/frame | `PreparedCall`, default build | `PreparedCall`, `-tags goffi_jit` |
|---:|---:|---:|---:|
| 100 | 46 µs | 43 µs | 32 µs (−30%) |
| 1000 | 274 µs | 270 µs | 134 µs (−51%) |
| 5000 | 1256 µs | 1226 µs | 582 µs (−54%) |

That is 60 to 90 ns saved per call. On Apple M4 with Metal the bridge saves a
similar ~60 ns per draw, but a Metal draw costs about 0.9 µs inside Metal, so
frames get only 6–8% faster.

Microbenchmarks (Xeon, linux/amd64, medians of 10): `IntArgs` 177 → 98 ns,
`MultipleArgs` 247 → 150 ns, `StringOutput` 179 → 100 ns. A call that spends
its time in C (`getpid`, 880 → 851 ns) gains only goffi's share.

## Design

### W^X on each OS

No page is ever writable and executable at the same time.

- **linux, darwin:** a chunk is mapped read-write with `mmap`, filled, and
  then made read-execute with `mprotect` (after the instruction cache flush on
  arm64). It is never made writable again.
- **macOS hardened runtime:** tested on macOS 26.5 (Apple M4), ad-hoc signed
  with `--options runtime`. That runtime is enforced there: it refuses
  `MAP_JIT` without `com.apple.security.cs.allow-jit`. The RW→RX sequence
  above still works with no entitlement at all, and with `allow-jit` or
  `allow-unsigned-executable-memory`. `MAP_JIT` and
  `pthread_jit_write_protect_np` exist for memory that must be writable and
  executable at once, toggled per thread; bridges never need that, so goffi
  uses neither. If a future macOS refuses the RW→RX change, see the next item.
- **A refused seal:** if a platform refuses to make a chunk executable (an
  SELinux `execmem` denial, a Windows process under Arbitrary Code Guard),
  the call through it reports that it did not run. `PreparedCall` then takes
  the generic path, and no bridges are compiled for the rest of the process.
  `TestSealRefused` covers this.
- **windows/amd64:** `VirtualAlloc` read-write, then `VirtualProtect`
  `PAGE_EXECUTE_READ` and `FlushInstructionCache`. Each chunk registers a
  function table with `RtlAddFunctionTable`. Every bridge starts with the same
  `push rbp; mov rbp, rsp`, so one `UNWIND_INFO` per chunk lets an exception
  raised in C unwind through any bridge (`TestUnwindInfo`).

### arm64 instruction cache

Before a chunk is sealed, the data cache is cleaned to the point of
unification and the instruction cache is invalidated over the chunk. On linux
this is `DC CVAU` and `IC IVAU` per cache line, with line sizes from `CTR_EL0`,
then `DSB ISH` and `ISB` (`internal/jit/icache_linux_arm64.s`). On darwin it
is `sys_icache_invalidate`. The seal happens under the install lock and
before the first call through the chunk, and nothing writes the chunk after
that, so every thread sees the finished code.

### Executable memory lifetime and the zero-allocation goal

All allocation happens when the call is prepared. `NewPreparedCall` copies the
bridge into the current open chunk, or reuses an identical bridge installed
before. The first call through any bridge in a chunk seals it, and bridges
prepared after that go into a new chunk. A binding that prepares its
functions at load time, as wgpu does, fills one or two pages.

Chunks are never unmapped. A call through a bridge may be running on another
thread at any moment, and nothing marks a point when none is. Mapped chunk
memory is capped at 4 MiB. A program that prepares a new signature after every
call maps a page for each one, 1024 signatures with 4 KiB pages; past the
cap, new signatures keep the generic path (`TestMappedCap`).

`PreparedCall.Call` does not allocate (`TestPreparedCallDoesNotAllocate`, in
both builds).

### Entering the bridge and the GC

A bridge is entered through `runtime.cgocall(entry, &frame)`, the same
runtime entry that goffi's generic path reaches through its assembly
trampolines (`internal/syscall`). The goroutine is in a syscall for the
duration, the GC runs concurrently, and C may call back into Go. The frame
holds `fn`, `&avalue[0]`, `rvalue` and the errno function:

- The frame lives on the goroutine stack. A Go callback during the C call can
  grow that stack and move it, so the bridge copies every frame field into
  its own frame on the system stack before it calls C and never reads the Go
  frame afterwards. `TestBridgeCallbackMovesStack` runs a callback that moves
  the stack under `GODEBUG=efence=1`, which makes the old stack fault.
- The bridge reads `avalue` and the argument values before the C call, while
  the goroutine stack cannot move: the goroutine runs no Go code, and the GC
  does not shrink the stack of a goroutine in a syscall.
- The bridge stores a scalar result into `rvalue` from machine code, after the
  C call. That is the one difference from the generic path, which stores the
  result from Go. `rvalue` must therefore be memory that does not move.
  `PreparedCall.Call` (and `jit.Call`) make `rvalue` and `avalue` escape, as
  `CallFunction` does, so ordinary callers get heap memory. A caller that hides
  `rvalue` from escape analysis must pass memory that does not move, or nil.
- Chunks are not Go memory, and bridges hold no Go pointers, so the GC neither
  scans them nor needs to. The `Code` and chunk records are ordinary heap
  objects, which the install table keeps alive.
- The generic path turns a nil argument pointer into a Go panic. A bridge
  would fault in C instead, so `jit.Call` checks for nil and lets the generic
  path panic.

### One source of ABI layout, and the drift guard

The generators do not have their own model of the ABI:

- System V amd64 places each argument with `SysVAllocator.placeScalar`, the
  allocator `Execute` uses, and extends narrow integers as `scalarWord` does.
- arm64 uses `layoutArgs`, the function `Execute` uses for AAPCS64, Apple's
  variant (variadic arguments on the stack, packed stack arguments) and
  Windows.
- Win64 puts argument i in slot i, the same mapping `Execute` uses.

`TestBridgeMatchesExecute` (`internal/arch/{amd64,arm64}`) guards against
drift. It takes 3000 random scalar signatures, variadic ones included on
arm64, and calls an assembly probe through the bridge and through `Execute`.
The probe records every argument register and every stack word a signature
can reach, 42 slots on Win64. The two paths must deliver the same bits, result
bytes and errno. A change to the generic layout that a generator does not
follow fails this test. `TestBridgeCalls` and
`TestPreparedCallMatchesCallFunction` call real libc and libm functions
(`abs`, `strlen`, `memcmp`, `pow`, `ldexpf`, `srand`, and `snprintf` with
variadic ints and doubles that reach the stack) through all three paths.

On a platform that runs bridges, the bridge tests fail rather than skip when
a bridge is not compiled or does not run. They skip only on platforms without
bridges, or with `GOFFI_JIT=0`.

### errno

- **linux, darwin:** the bridge calls `__errno_location` or `__error` right
  after the C function, on the same thread, as the generic trampoline does.
- **windows/amd64:** the bridge clears `TEB.LastErrorValue` before the call
  and reads it right after (`gs:[0x30]`, offset `0x68`). This is what the
  runtime's `asmstdcall` does for `syscall.SyscallN`, which the generic path
  uses, so both return `GetLastError` (#133). `TestBridgeErrno` checks it
  with `SetLastError`.

### Go versions

The bridge's only runtime dependency is `runtime.cgocall`, which goffi's
generic path already reaches through `//go:linkname`, so bridges are tied to
the Go version exactly as goffi already is. Tested: Go 1.27.0 (the go.mod
minimum) and 1.27.5, cgo on and off, plus `-race`. CI runs the tagged suite
on the go.mod minimum on every hosted runner.

### Maintenance surface

All of it is behind the tag:

| | lines |
|---|---:|
| `internal/jit` (memory, sealing, unwind tables, icache, call) | ~420 |
| `internal/arch/amd64/jit*.go` (shared encoder, System V, Win64) | ~360 |
| `internal/arch/arm64/jit.go` | ~220 |
| `ffi/prepared*.go` (`PreparedCall`; exists in every build) | ~120 |

The encoders emit a fixed set of instruction forms: loads and stores of each
width, register moves, `call`/`blr`, and the prologue and epilogue. They
cover scalars only, so a new ABI rule for scalar placement lands in the
shared layout code, and `TestBridgeMatchesExecute` reports a generator that
does not follow it.

### Proof on the primary targets

Each target ran both builds (`go test ./ffi ./internal/...`, with and
without `-tags goffi_jit`) on 2026-12-15:

| target | host | bridges |
|---|---|---|
| linux/amd64 | Ubuntu 24.04, Go 1.27.0 and 1.27.5, cgo on and off, `-race` | run |
| linux/arm64 | Ubuntu 24.04 VM, Go 1.27.1 | run |
| darwin/arm64 | macOS 26.5, Apple M4, Go 1.27.3; also hardened runtime | run |
| darwin/amd64 | the same Mac under Rosetta 2 | run |
| windows/amd64 | Windows 11 x64 VM, with the C test library | run |
| windows/arm64 | Windows 11 arm64 VM | generic path |

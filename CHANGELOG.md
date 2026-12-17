# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.6.10] - 2026-12-15

### Fixed
- **arm64: small structs are passed with each target's alignment rules, and Windows arm64 variadic calls use no V registers.** A composite of 16 bytes or less was aligned on the stack by its own alignment and never started at an even X register, and a Windows arm64 variadic function passed its float and HFA arguments in V registers. The layout now follows AAPCS64, the Apple ARM64 doc and clang: natural alignment — the largest alignment of the members; `aligned(16)` on the struct itself does not count — decides the even-register and stack alignment (the struct's own alignment on Windows, its own at least 8 on Apple, which never skips an odd X register); an HFA on the stack takes its natural alignment on AAPCS64 and Windows and its element alignment on Apple; and Windows variadic arguments — floats, HFAs and over-aligned structs included — go in contiguous 8-byte slots of one area, X0–X7 then the stack, with a composite allowed to start in X7 and end on the stack, and an over-aligned one at a 16-byte boundary as MSVC's `va_arg` reads it. These are the arm64 failures the generated ABI conformance test reported ([#144](https://github.com/go-webgpu/goffi/issues/144)). ([#158](https://github.com/go-webgpu/goffi/pull/158), by [@cssbruno](https://github.com/cssbruno))
- **Windows amd64 and arm64: a struct passed by reference does not allocate per call when its copy fits a 512-byte inline buffer.** AAPCS64 passes a struct over 16 bytes, and Win64 one of any size but 1, 2, 4 or 8 bytes, as a pointer to a copy the caller owns; both call paths built that copy with `make` on every call (arm64 also pinned it), so each such argument cost a heap allocation — two per Metal `dispatchThreadgroups:threadsPerThreadgroup:` kernel launch on Apple Silicon, which passes two 24-byte `MTLSize` values. The pool now reuses the `Copies` object, whose 512-byte inline buffer holds typical calls; a larger copy still allocates a heap buffer on each call (`internal/arch/argcopy`). Tests check zero allocations for one and two by-reference arguments that fit the inline buffer, correct passing of a 600-byte struct through the heap path, and that a copy stays valid when a callback re-enters Go, grows the goroutine's stack and makes a by-reference call of its own. ([#159](https://github.com/go-webgpu/goffi/pull/159), by [@samyfodil](https://github.com/samyfodil))
- **System V amd64: a refilled argument block keeps inline stack words, avoiding an extra allocation for calls with up to 16 stack words.** `CallNFloatErrno` takes its argument block from `syscallArgsPool` and keeps the stack words in `args.words`; a block the pool made anew had a nil slice, so the first call it served that passed a stack argument allocated the slice outside the pool — a Vulkan command recorder calling `vkCmdPipelineBarrier` (ten arguments, four on the stack) read one to four such allocations per token after a garbage collection. The block now has room for 16 stack words and the pool's `New` points `words` at it, so a refill is one allocation inside `sync.Pool`; a call needing more than 16 words still grows the slice once per block. ([#161](https://github.com/go-webgpu/goffi/pull/161), by [@samyfodil](https://github.com/samyfodil))

## [0.6.9] - 2026-12-14

### Added
- **Verified musl/Alpine support: a default `CGO_ENABLED=0` build runs once `PT_INTERP` names the musl loader.** musl resolves the glibc SONAMEs (`libc.so.6`, `libdl.so.2`, `libpthread.so.0`) to itself through the loader's reserved-name rule, so no SONAME rewriting and no build tag are needed — build natively on Alpine or pass `-ldflags="-I /lib/ld-musl-<arch>.so.1"`. New `cmd/musl-probe` runs the call path, errno capture, callbacks, fakecgo thread creation and a non-reserved SONAME inside a real Alpine userland; `ffi/musl_interp_test.go` pins the interpreter and the `DT_NEEDED` set; the `musl-alpine` CI job runs the probe on native amd64 and arm64 with a negative control. Based on the probe and script from [#87](https://github.com/go-webgpu/goffi/pull/87) by [@unxed](https://github.com/unxed).
- **`llms.txt`** ([llmstxt.org](https://llmstxt.org/) format): what goffi does, the rules that trip people up (pointer-to-value `avalue`, keeping Go memory alive, type limits, the cgo linking issue) and links to the API reference, docs and examples.
- **`docs/CALLBACK_ABI.md`: what `NewCallback` accepts on each platform** — integers, floats and (amd64 Unix) structs; `uintptr`-sized values only on Windows; why arm64 rejects struct arguments, what AAPCS64 needs for them and how to test an implementation; the pointer workaround (#84, by @unxed).
- **Linux cgo builds can load libraries through cgo with `-tags goffi_cgo_dl`.** With `CGO_ENABLED=1`, goffi's `cgo_import_dynamic` stubs link only with the internal linker, so a Linux binary that contains goffi and any other cgo package, or is linked with `-linkmode=external`, `-buildmode=c-shared`/`c-archive`, or built with `-race` where the race runtime cannot be linked internally, failed with `unhandled relocation … (SDYNIMPORT)` ([#72](https://github.com/go-webgpu/goffi/issues/72)). The new tag swaps the stubs for a cgo bridge (`internal/dl/dl_linux_cgo.go`) that calls `dlopen`, `dlsym` and the errno accessor directly and links in every mode; the default profile, with or without cgo, stays on the pure-Go stubs and the internal link, and FreeBSD keeps the old limitation. The bridge is covered by a linktest module that links goffi with another cgo package and with purego in both link modes and builds `c-shared` and `c-archive`, by glibc 2.28 and 2.35 container jobs, and by `-race` runs; a build with both `goffi_static` and `goffi_cgo_dl` fails with the conflict named, and the README's new dl-profiles table lists each profile and its link mode. ([#118](https://github.com/go-webgpu/goffi/pull/118), by [@dvoyni](https://github.com/dvoyni))
- **NetBSD amd64 and arm64 support.** NetBSD takes the dlopen family and errno from libc (`__errno`), joins the Unix-family build constraints, and resolves `ffi.callbackTrampoline` as code on both architectures; `RTLD_LOCAL` is 0x200 there, pinned by a test. `scripts/check-platforms.sh` now owns the platform table — every supported target builds, links a real consumer binary and keeps the callback trampoline a TEXT symbol, and a pending target that starts building fails the check — replacing the cross-compile job. A new `test-netbsd` job runs the full suite in a NetBSD 10.2 VM with `CGO_ENABLED=0` and `=1` on Go 1.27, with the C-backed end-to-end tests required; `docs/PLATFORMS.md` says per row what is runtime-tested and what is build/link verified, and NetBSD arm64 is cross-compiled and build/link verified only. Carried forward from [#88](https://github.com/go-webgpu/goffi/pull/88) by [@unxed](https://github.com/unxed), who keeps the commit's authorship. ([#142](https://github.com/go-webgpu/goffi/pull/142))
- **`ErrNoCgoRuntime`: `-tags nofakecgo` without a cgo runtime now returns an error instead of dying.** The tag drops goffi's fakecgo for binaries that get a cgo runtime from another package (purego, [#22](https://github.com/go-webgpu/goffi/issues/22)); without one, the first `LoadLibrary`, `GetSymbol` or `CallFunction` — including a function pointer that did not come from `GetSymbol` — died with `fatal error: cgocall unavailable`. All three now check `runtime.iscgo` and return the new exported `ffi.ErrNoCgoRuntime` (wrapped in a `*LibraryError` by the loader calls) on Linux, macOS, FreeBSD, NetBSD and Android arm64; the error is defined in every build so callers can always use `errors.Is`. `internal/nofakecgocheck` runs in CI with the tag and requires the error from all three calls. ([#132](https://github.com/go-webgpu/goffi/pull/132), by [@cssbruno](https://github.com/cssbruno))

### Changed
- **Go 1.27 is the minimum supported Go version.** Requires Go 1.27 or newer (was Go 1.25). `go.mod` now declares `go 1.27.0` (the examples and the linktest module follow). Go 1.25 left the support window when 1.27 shipped, and 1.26 leaves it when 1.28 ships (~February 2027); supporting one release at a time keeps the test matrix honest. CI reads the floor from `go.mod` (`go-version-file` in setup-go) with `GOTOOLCHAIN=local`, and a `stable` alias leg covers the current Go release window; the next Go release joins the window when it ships. Users on Go 1.25 or 1.26 must build with Go 1.27 or newer (the module's `go` line makes the `go` command switch toolchains automatically unless `GOTOOLCHAIN=local` is set).
- **Contributors run the checks CI runs; `scripts/pre-release-check.sh` is gone.** It duplicated the CI jobs and had drifted from them. `CONTRIBUTING.md` lists the checks: format, lint on every target, tests and the race detector.
- **`.gitignore` rules are anchored to the repository root.** Bare file names such as `INDEX.md` matched in every directory and could hide public files; scratch patterns (`test_*`, `QUICK_START*.md`, …) now apply to the root only. Binaries built in an example directory, profiles (`*.prof`) and coverage files (`coverage.*`) are ignored. A root `.mcp.json` (it holds absolute local paths) is ignored too.
- **System V amd64: scalar arguments skip the struct classification path.** Every call ran the full System V placement twice — once in `sysvStackBytes` to size the stack and once in `Execute` to place the values — for every argument, structs included. Integers, pointers, floats and doubles are one eightbyte and now go through `placeScalar`: an SSE register for float and double, an integer register otherwise, or one stack word once that class runs out; structs still go through `place`. A randomized test runs 2,000 argument lists through both paths and checks the same registers, stack words and allocator state; on linux/amd64 `BenchmarkGoffiMultipleArgs` drops from 181.1 to 120.8 ns (−33.3%) and allocations are unchanged. ([#119](https://github.com/go-webgpu/goffi/pull/119), by [@samyfodil](https://github.com/samyfodil))
- **Contributors leave `CHANGELOG.md` to the maintainers.** `CONTRIBUTING.md` told contributors to add an `[Unreleased]` entry and to record a new platform in the changelog. The release note, the feature steps and the platform steps now say that the maintainers write the entry at release time, in one voice, crediting the pull request. ([#127](https://github.com/go-webgpu/goffi/pull/127))
- **README: errno capture is described, not ranked.** The README called goffi the first pure-Go FFI on Linux with errno capture — a claim nothing in the repository can prove. The row now says what the code does: errno is read in assembly right after the C call returns, before the goroutine can move to another thread. ([#117](https://github.com/go-webgpu/goffi/pull/117))

### Fixed
- **Windows amd64: ordinary calls no longer allocate.** The call path built its argument slots with `make([]uintptr, n)`; the compiler keeps that on the stack only for small lengths, so from five slots up every call cost one heap allocation (48–64 B — one allocation on every Vulkan wrapper call with five or more arguments, found in wgpu's Windows benchmarks). The slots now live in a fixed stack array, as on the Unix paths, and a Windows test asserts zero allocations for one- and five-slot calls on Go 1.25 and 1.27. ([#126](https://github.com/go-webgpu/goffi/pull/126))
- **arm64: every call with arguments allocated its argument layout.** Since v0.6.6 the arm64 call path built the layout of the arguments with `make([]argLoc, n)` in a function that returned it, so the slice escaped to the heap: one allocation (56 bytes per argument) per call on Linux, macOS, Windows and FreeBSD arm64, where v0.6.3 made none. The call now computes each argument's location as it places the value, keeps no layout and allocates nothing, with the same layout rules `PrepareCallInterface` checks against; calls are also faster (on an Apple M4, `BenchmarkGoffiOverhead` 60.4 → 56.1 ns, `BenchmarkGoffiMultipleArgs` 114.6 → 88.3 ns). New tests check that calls with one and three arguments make no allocation on arm64, and that a hand-built `CallInterface` whose arguments do not fit on the stack is still an error at the call. ([#124](https://github.com/go-webgpu/goffi/issues/124), [#125](https://github.com/go-webgpu/goffi/pull/125))
- **Type descriptors that cannot describe a C type are rejected, and the layout bugs behind them are fixed.** `PrepareCallInterface` now validates every descriptor's size and alignment and returns a `*TypeValidationError` for one whose alignment is neither 0 ("not given") nor a power of two, whose struct is smaller than its members, whose member is nil, or whose size exceeds 1 GiB; such descriptors (hand-filled ones skip `initializeCompositeType`) previously reached the layout code unchecked, laid structs out wrongly or wrapped the stack-size sum to 0, and a nil member panicked. The rest of the change:
  - alignment 0 is laid out at the natural alignment of the member's kind, as C does: `{uint32; int32}` with the second member's alignment left at 0 came out 4 bytes, and `align(x, 0)` reset the running size;
  - a struct's own alignment caps its members', as `#pragma pack(n)` does, so the README's packed `{Size: 5, Alignment: 1}` form is valid as documented;
  - at call time, an argument larger than the 64 KiB stack area is an error on System V before the size sum can wrap; the arm64 and Windows amd64 paths reject an argument over 1 GiB, and a struct result over 1 GiB with a nil `rvalue` is a `*TypeValidationError` instead of a `make` panic;
  - `FixedArgCount` is reset in `PrepareCallInterface` and set before the platform stack check, so a `CallInterface` reused after a variadic prepare no longer puts the second argument of `f(a, b)` on the stack on Apple arm64, and 1 fixed + 8 variadic int64 no longer pass a check their 64 bytes of stack do not fit;
  - arm64 counts each element of a float-array member in an HFA: `struct { float v[4]; }` written as one 16-byte `FloatType` went in one V register instead of four.

  ([#131](https://github.com/go-webgpu/goffi/pull/131), by [@cssbruno](https://github.com/cssbruno))
- **Windows: `types.CDecl` is the Win64 convention, `CallFunction` returns `GetLastError`, and calls take up to 42 argument slots.** Windows has one C calling convention, but `types.CDecl` (an alias of `UnixCallingConvention`) was classified by System V rules: `PrepareCallInterface` rejected 16 integer arguments, accepted 100 by-reference structs the call path then refused, classified struct results by System V rules and left out the shadow space. It now resolves to Win64, as `DefaultCall` does. On Windows amd64 the errno result is now the last-error value `syscall.SyscallN` reads right after the call — it cannot be read afterwards, because `syscall.GetLastError()` is itself a `SyscallN` call that clears the value first and always returns 0 — and, as on Unix, it is meaningful only when the function reports failure (`CreateEventW` with an existing name succeeds and returns `ERROR_ALREADY_EXISTS`); Windows arm64 still returns 0. The slot limit rises from 13 to 42, `SyscallN`'s fixed bound on Go 1.25 and 1.26 (42 is goffi's own cap on Go 1.27, whose `SyscallN` passes a slice), so functions such as `CreateFontW` (14 parameters) can be called; argument counting now matches Win64 (one slot per argument plus one for a hidden struct-result pointer) instead of counting by register class, which accepted calls the call path rejected and rejected valid ones. ([#133](https://github.com/go-webgpu/goffi/pull/133), by [@cssbruno](https://github.com/cssbruno))
- **fakecgo amd64: `threadentry_trampoline` reserves the spill slot for `threadentry`'s argument.** The trampoline called the ABIInternal `threadentry` without reserving the stack slot its register argument needs; an unoptimized `threadentry` (`-gcflags=all=-N -l`) stored the argument exactly where `PUSH_REGS_HOST_TO_ABI0` had saved BX for the C caller, and on darwin/amd64 `_pthread_start` reads the exiting thread's `pthread_t` from BX, so thread exit hung in debug builds on an Intel Mac. The trampoline now does `ADJSP $8` around the call; the regression test and helper from [ebitengine/purego#568](https://github.com/ebitengine/purego/pull/568) fail on the old code on any amd64, and CI runs an unoptimized leg on ubuntu-latest and macos-15-intel. ([#123](https://github.com/go-webgpu/goffi/issues/123), [#162](https://github.com/go-webgpu/goffi/pull/162); reported by [@AnyCPU](https://github.com/AnyCPU))
- **fakecgo arm64: the trampolines reserve the callees' argument spill slots.** The arm64 trampolines called ABIInternal Go functions without a frame, so the callees' home slots for register arguments were not reserved and the second argument of a two-argument callee landed on the first word of the C caller's frame. `x_cgo_init` takes four arguments on Android and two on the other Unix targets, so its trampoline declares 32 bytes of frame (four slots, 48 effective with the saved R30/R29) and the one-argument trampolines 8 bytes each. New probes seed a marker in a fake C caller's frame and check where the callee's register arguments land, with a frame-room assertion that exercises the four-slot Android signature on linux/arm64; the unoptimized CI legs run on ubuntu-24.04-arm and macos-latest. ([#163](https://github.com/go-webgpu/goffi/pull/163))
- **System V amd64: variadic callees are told that XMM0–XMM7 may hold arguments.** The trampoline set AL to 0 on every call; a variadic callee reads AL as an upper bound on the number of vector registers holding arguments, and with 0 it does not save XMM0–XMM7 for `va_arg`, so every `float` or `double` variadic argument was garbage — `snprintf("%.2f")` printed `0.00`, and a C `sum_variadic_doubles` returned 1.6e-309 instead of −6.125. AL is now 8, the bound that is correct for any call; callees that are not variadic ignore it. A new end-to-end test passes double variadic arguments and fails on the old code. ([#120](https://github.com/go-webgpu/goffi/pull/120), by [@samyfodil](https://github.com/samyfodil))

## [0.6.8] - 2026-11-01

### Changed
- **Documented: a Go address must stay pointer-typed all the way to `avalue`.** The compiler keeps a `uintptr`'s target alive and unmoved only in the argument list of a call to a function implemented in assembly or marked `//go:uintptrescapes`; `CallFunction` and a binding's own wrapper functions are ordinary Go functions. A local whose address travels as a `uintptr` — for example through a wrapper parameter `ppData uintptr` — can stay on the goroutine stack, and when the stack moves during the call C writes into the old stack (found in wgpu's Vulkan `vkMapMemory` binding). The `CallFunctionContext` documentation and `SECURITY.md` now state the rule, the out-pointer pattern and when `runtime.Pinner` is needed, and that memory reachable from `rvalue` and `avalue` through pointer-typed values stays in place for the call. A new test lets C write through an out-pointer after a callback has moved the goroutine stack.
- **Documentation brought in line with the code.** The `ffi` package documentation now has a compiling example (`CallFunction` returns the errno first) and states that a prepared `CallInterface` may be shared by goroutines; it no longer starts with a file comment from `callback.go` (three callback files carried `// Package ffi` comments). The `types` package has a package comment. README, `docs/ARCHITECTURE.md`, `docs/PERFORMANCE.md`, `CONTRIBUTING.md`, `SECURITY.md` and `ROADMAP.md` now describe the current state: the Linux/FreeBSD `CGO_ENABLED=1` link limitation with other cgo code and its workarounds ([#72](https://github.com/go-webgpu/goffi/issues/72)) — README previously suggested `CGO_ENABLED=1` for exactly that case; the FreeBSD `-gcflags` needed with `CGO_ENABLED=0`; Windows amd64 calls through `syscall.SyscallN` rather than goffi assembly; callback signature rules per platform (the README callback example panicked on Windows); `avalue` slices escape, so building one per call costs one allocation; default builds are dynamically linked, not static; the GitHub Flow contribution workflow (there is no `develop` branch), license headers, and lint on every target; supported versions and reporting in `SECURITY.md`; the v0.6.8 and v0.7.0 plans and the libvips stress-test target ([#71](https://github.com/go-webgpu/goffi/issues/71)) in `ROADMAP.md`.

### Fixed
- **System V amd64 (Linux, macOS, FreeBSD): a struct argument over 72 bytes panicked.** goffi copied stack arguments into a fixed area of 9 words and checked its size only after writing, so a by-value struct of more than 72 bytes (webgpu.h's 96-byte `WGPUAdapterInfo`), or several large structs together, ended in `index out of range [15] with length 15` inside `CallFunction`. `PrepareCallInterface` did not catch it either: it counted a struct over 16 bytes as using no registers and no stack. The stack area is now sized from the arguments, as libffi does, up to 64 KiB (`amd64.MaxStackBytes`; libffi has no limit, the bound keeps the copy well inside the system stack the call runs on). An argument list that needs more is an error at `PrepareCallInterface` and, for a `CallInterface` filled in by hand, at the call — never a panic. The same call-time check now guards the Windows amd64 call path. ([#112](https://github.com/go-webgpu/goffi/issues/112))
- **System V amd64: a 9–16 byte struct argument was split between a register and the stack.** When fewer registers were left than the struct needs — a `{int64, int64}` after five integer arguments, a `{double, double}` after seven doubles, an `{int64, double}` after six integers — its first eightbyte went into the last register and the rest onto the stack, and the arguments after it were shifted. The ABI passes such an argument on the stack whole and leaves the register to later arguments (psABI §3.2.3; libffi `src/x86/ffi64.c`). The callee received wrong values without any error. Calls and Unix amd64 callbacks now follow the ABI; one argument layout (`internal/arch/amd64/layout_sysv.go`) serves `PrepareCallInterface`, the call and the callback decoder. ([#112](https://github.com/go-webgpu/goffi/issues/112))
- **System V amd64: nested struct members were classified as INTEGER.** An eightbyte holding floating-point members of a nested struct — `struct { struct { float x, y; } a, b; }`, arrays of floats in callbacks — was passed in a general-purpose register instead of XMM, and such a struct result was read from RAX:RDX instead of XMM0:XMM1. Members are now classified by their offsets at any depth, as libffi does. ([#112](https://github.com/go-webgpu/goffi/issues/112))
- **Unix amd64 callbacks: arguments past 114 stack words indexed past the frame.** `NewCallback` now counts the stack words of the signature and panics with a clear message past the same 64 KiB bound as calls.
- **Unix amd64: crash when a goroutine exits locked to its thread after a call.** `syscallN` saved its argument pointer above its own frame, into its caller's frame on the g0 stack. A goroutine that made a goffi call and then exited without `runtime.UnlockOSThread` crashed the process with SIGSEGV when its thread exited. Linux, macOS and FreeBSD amd64 were affected; arm64 and Windows were not. ([#108](https://github.com/go-webgpu/goffi/issues/108), [#109](https://github.com/go-webgpu/goffi/pull/109), reported and fixed by @aardwulf89)

## [0.6.7] - 2026-10-18

### Changed
- **License headers follow the code's origin.** goffi is MIT; only code derived from ebitengine/purego keeps purego's Apache-2.0 header and copyright line. Five original files written by the maintainer (`cmd/variadic-test/main.go`, `examples/struct/main.go`, `examples/struct/structlib.c`, `ffi/struct_return_e2e_amd64_test.go`, `ffi/variadic_e2e_test.go`) had an Apache-2.0 header copied from elsewhere and now carry the MIT header. Original files contributed under an Apache-2.0 header keep it until their authors agree to the change. A new CI check (`scripts/check-spdx.sh`) rejects an Apache-2.0 header without purego's copyright line on any other file.

### Added
- **CI: the test suite runs with the race detector.** The race detector needs cgo, so every `CGO_ENABLED=1` test job on Linux, macOS and Windows amd64 (and the FreeBSD VM job) also runs `go test -race`; windows/arm64 has no race detector. `-race` turns on checkptr, which stops a test when an `unsafe.Pointer` conversion reaches past a Go allocation — it catches the struct argument over-read fixed below.
- **CI: the test suite runs on FreeBSD.** GitHub has no FreeBSD runners, so FreeBSD amd64 was only cross-compiled. A new CI job runs `go test` with `CGO_ENABLED=0` and `CGO_ENABLED=1` on FreeBSD 14 and 15 in a VM, on Go 1.25 and the latest stable Go, with the base system C compiler for the C-backed end-to-end tests; it is required for merging. FreeBSD arm64 is still cross-compiled only.

### Fixed
- **A `types.CallInterface` written as a struct literal returned some structs wrong.** Without `PrepareCallInterface`, `Flags` stays 0. Arguments do not depend on it, but struct results do: on System V amd64 a 9–16 byte struct with a floating-point eightbyte (`{double, double}` such as `CGPoint`, `{int64, double}`, `{double, int64}`) was read from RAX:RDX instead of XMM0/XMM1, and on arm64 an HFA (e.g. `{double, double}`) was read from X0:X1 instead of D0–D3, and a struct larger than 16 bytes was called without the indirect result register X8. No error was returned. `CallFunction` now classifies the struct result of such a CallInterface on each call, on a copy, so a CallInterface shared between goroutines is never written; a CallInterface from `PrepareCallInterface` takes the same path as before. A nil `ReturnType` is now an `*InvalidCallInterfaceError` instead of a nil-pointer panic, and so is a struct result whose `Size` or `Alignment` is not set (only `PrepareCallInterface` computes them). The `types.CallInterface` documentation now describes both ways of filling it.
- **Windows amd64: structs of any size other than 1, 2, 4 and 8 bytes were returned and passed wrongly.** Win64 returns such a struct through a hidden pointer to caller memory passed as the first argument; goffi did not pass it, so the callee treated whatever RCX held — the first real argument, if any — as the result address (in CI, a function returning a 16-byte struct crashed with an access violation in the callee), and goffi then stored RAX into the result buffer. The pointer is now passed and the callee writes the result into `rvalue`. Struct arguments of those sizes are passed as a pointer to a copy, as Win64 requires, instead of a pointer to the caller's value, which the callee was free to modify. The struct-return and `{float, float}` argument tests no longer skip on Windows.
- **amd64 and arm64: a struct result smaller than 8 bytes overwrote the memory after it.** The result register was stored as a whole 8-byte word into `rvalue`, which is the caller's struct; for a 3-byte struct five bytes past it were overwritten. Exactly the struct's size is written now.
- **System V amd64 (Linux, macOS, FreeBSD): a struct argument of 3, 5, 6 or 7 bytes was read past its end** (as a 4- or 8-byte word); under `-race` checkptr stopped the program (`converted pointer straddles multiple allocations`). Struct arguments and the bytes of their last eightbyte are now read with their exact size.
- **System V amd64: a struct of one eightbyte of only `float`/`double` members (`{float}`, `{double}`, `{float, float}`) was read from RAX**; the ABI returns it in XMM0. It is now read from XMM0. Win64 is unchanged: it returns such structs in RAX.
- **arm64: a struct of a single `float` or `double` was read from X0**; as a one-member HFA it is returned in S0/D0. It is now read from there.
- **A nil `rvalue` for a struct larger than 16 bytes crashed in the callee** on System V amd64 and arm64: the result is returned through a hidden pointer, which was then nil. As with libffi, goffi now supplies a temporary buffer for every result returned through a hidden pointer (on Win64 also for the sizes above) and discards it.
- **Linux, macOS, FreeBSD: the error of a failed `LoadLibrary` or `GetSymbol` could belong to another call, or be garbage.** `dlerror()` reports the calling thread's last dynamic-linking error, and its string is valid only until the next `dlerror()` on that thread. goffi called `dlopen`/`dlsym` and `dlerror` in two separate runtime calls, between which the goroutine could move to another OS thread and another goroutine could use the first one. With 32 goroutines failing at once, errors said `unknown error`, named another goroutine's library or symbol, or contained bytes of a freed string. The failed call, `dlerror()` and the copy of its message now run on one locked OS thread. A new test fails loads and lookups from many goroutines and checks that each error names its own library or symbol.
- **Tests on FreeBSD.** The first runs on FreeBSD found two gaps; neither affected programs that use goffi. The `internal/arch/amd64` tests could not start (`ld-elf.so.1: /lib/libc.so.7: Undefined symbol "environ"`): their test binary used the C library without `internal/fakecgo`, which supplies `environ` on FreeBSD, as the `ffi` package always does. Seven tests that call the system C library were skipped because they did not know its name on FreeBSD; the C and math library names now live in one place for all tests.

## [0.6.6] - 2026-10-16

### Changed
- **`CallFunction` and `CallFunctionContext` require exactly one argument value per argument type.** The documentation always said so, but nothing checked it: with fewer values, amd64 called the function with whatever the missing registers held (Unix) or indexed past the end of the slice (Windows), and arm64 returned an untyped error; extra values were ignored on every architecture. A count mismatch is now an `*InvalidCallInterfaceError` with `Field: "avalue"`, returned before the call.

### Fixed
- **Callbacks on Unix (amd64, arm64): `float32` arguments and float return values were wrong.** A C caller passes a `float` as single precision in the low 32 bits of XMMn / Sn (and of its 8-byte stack slot), but `callbackWrap` read the slot as a `float64` and converted it, so the Go callback received garbage (0 for typical values). For results, the dispatcher only loaded RAX / X0 and never set XMM0 / D0: a `float32` result reached C as garbage, and a `float64` result was correct only because XMM0 happened to still hold it. The arguments are now decoded from their bit patterns, and the dispatcher loads the result word, kept in its native register representation, into both the integer and the floating-point result register, as the System V and AAPCS64 calling conventions require. Named float types (`type Celsius float32`) are accepted as arguments too. `TestCallback_Float32Args` encoded its arguments as doubles and so mirrored the bug; it now uses the real layout, and new end-to-end tests let C code from `ffi/testdata/structtest.c` call Go callbacks with float and double arguments in registers and on the stack, and with float, double and integer results. Windows callbacks, which accept only `uintptr`-sized values, are unchanged. ([#93](https://github.com/go-webgpu/goffi/issues/93))
- **Tests: the C-backed end-to-end tests no longer skip when the C test library fails to build.** They skip only when that is impossible — no C compiler for the test's architecture (none installed, or one that targets another architecture, as the x86-64 MinGW gcc on Windows arm64) or a `goffi_static` build — and say why; a compiler error or a library that does not load fails the test run. CI sets `GOFFI_REQUIRE_TESTLIB=1` on every runner that has a compiler for its own architecture.
- **arm64: several kinds of arguments were passed wrongly.** The arm64 call path is rewritten around one layout function that follows AAPCS64 as libffi implements it, plus Apple's arm64 rules; it found and fixes these, all verified with C callers on native Linux and macOS arm64 runners:
  - **Structs mixing integer and floating-point members** (`{int64, double}`, `{double, int64}`) put the floating-point member in a V register; AAPCS64 passes any composite of at most 16 bytes that is not an HFA as raw bytes in X registers. The callee read garbage. ([#97](https://github.com/go-webgpu/goffi/issues/97))
  - **An HFA that did not fit in the remaining V registers** was spread over one 8-byte stack slot per element instead of being copied to the stack as one block. ([#97](https://github.com/go-webgpu/goffi/issues/97))
  - **A composite of at most 16 bytes that did not fit in the remaining X registers** was passed by reference instead of being copied to the stack. Composites larger than 16 bytes are now passed as a pointer to a copy, as AAPCS64 requires, so the callee can no longer modify the caller's Go value. ([#97](https://github.com/go-webgpu/goffi/issues/97))
  - **Arguments past the stack area were dropped without an error.** The argument-count check used amd64's limits on every architecture (6 integer registers, 9 stack slots), while the arm64 path has 8 and 7; e.g. sixteen `double`s passed the check and the sixteenth reached C as 0. `PrepareCallInterface` now computes the exact stack size on arm64 and returns `ErrTooManyArguments`. ([#97](https://github.com/go-webgpu/goffi/issues/97))
  - **macOS: stack arguments narrower than 8 bytes** (`int32`, `float`, `int8`, `int16`, ...) were placed and, in callbacks, read one per 8-byte slot; Apple's arm64 ABI packs them at their natural size and alignment, so the second of two such arguments was misplaced. Calls and callbacks now use Apple's layout; variadic arguments keep their 8-byte slots. ([#96](https://github.com/go-webgpu/goffi/issues/96))
- **`types.IntTypeDescriptor` (C `int`) did not work as an argument on amd64 or as a result anywhere.** On amd64 an `int` argument fell into the branch meant for composites and C received the address of the value instead of the value, without an error. As a result type, `int` was rejected with `ErrUnsupportedReturnType` on amd64 and arm64. `int` is now passed and returned as a signed 32-bit integer, like `SInt32TypeDescriptor`, with end-to-end tests for arguments in registers and on the stack and for the result. ([#99](https://github.com/go-webgpu/goffi/issues/99))
- **amd64 Linux, macOS and FreeBSD: negative `int8` and `int16` arguments reached clang-built functions as large positive values.** goffi zero-extended signed narrow integers into the argument register. The System V psABI leaves the upper bits unspecified and gcc re-extends in the callee, but clang relies on the caller having extended `char` and `short` to 32 bits: Apple clang compiles `int64_t f(int8_t a) { return a; }` to `movslq %edi, %rax`, so `f(-3)` returned 253. Signed `int8`, `int16` and `int32` arguments are now sign-extended, as libffi does. Arguments passed on the stack were not affected (clang re-extends them when loading), and Windows is unchanged: the Microsoft x64 convention does not rely on the caller extending them, and libffi zero-extends there too.

## [0.6.5] - 2026-10-16

### Changed
- **README no longer carries version numbers.** The per-version roadmap table and the stale version footer are gone (the plan lives in `ROADMAP.md` and the milestones, the history in this file), and the platform table now says how each target is verified: native CI test runners for Linux, Windows and macOS on amd64 and arm64; cross-compiled build and test build for FreeBSD.
- **CI: Android arm64 jobs are informational, not a merge gate.** Android is a preview platform (`docs/ANDROID.md`: physical-device startup validation is still pending), but `android-cross` was in `CI Success`'s `needs`, so an Android-only failure, including the October 2026 `setup-android` breakage outside goffi, blocked every pull request. The jobs still run and show on each PR; they go back into the required set once Android leaves preview.
- **Docs: hold pointer arguments in `unsafe.Pointer` variables, never `uintptr`.** A `uintptr` hides the target from escape analysis, so a local it points to can stay on the goroutine stack and move before the C function runs; Go pointers stored in memory that C reads must be pinned with `runtime.Pinner`. The package docs say so now, and the README `strlen` example no longer uses a `uintptr`. Two of goffi's own tests had this bug and failed at random on linux/arm64.
- **CI: every supported target is linted.** `.golangci.yml` no longer sets `build-tags: [linux]` (a GOOS-named tag adds files instead of switching the target, so linting off Linux type-checked nothing), and a new `lint-targets` job lints linux/arm64, darwin, windows and freebsd (amd64 and arm64) plus linux/amd64 with `CGO_ENABLED=1`; android/arm64 is linted in the informational Android job. Until now CI linted only linux/amd64.
- **CI: tests run natively on every production target with a hosted runner** — Linux, Windows and macOS, each on amd64 and arm64 (`ubuntu-24.04-arm`, `windows-11-arm` and `macos-15-intel` are new; until now linux/arm64, windows/arm64 and darwin/amd64 were only cross-compiled), on Go 1.25 and Go stable, with an informational Go tip job and a weekly scheduled run. The fakecgo set\*id tests also run as root on Linux, and the cross-compile job builds every FreeBSD test package and checks the FreeBSD `DT_NEEDED` entries and the NetBSD fakecgo layouts.

### Fixed
- **macOS / FreeBSD (`CGO_ENABLED=0`): new runtime threads started with all signals unblocked.** `internal/fakecgo` defined `SIG_BLOCK`/`SIG_UNBLOCK`/`SIG_SETMASK` once with the Linux values 0/1/2, but Darwin, FreeBSD and NetBSD use 1/2/3. `pthread_sigmask(SIG_SETMASK, ...)` in `_cgo_sys_thread_start` therefore ran as `SIG_UNBLOCK`: instead of blocking every signal across `pthread_create`, it unblocked them, and the "restore" afterwards unblocked the saved mask instead of reinstating it. A signal arriving on the new thread before the runtime set up its g0 stack could crash the process (`signal 27 received on thread with no signal stack` under the profiler). The constants are now defined per OS with each system's values. Linux and Android were not affected. Ported from [ebitengine/purego#553](https://github.com/ebitengine/purego/pull/553) (reported in [purego#552](https://github.com/ebitengine/purego/issues/552)); goffi's `internal/fakecgo` derives from purego's.
- `internal/fakecgo`: `TestSighowMatchesSystemHeaders` compiles a probe with the system C compiler and checks the three constants against the host's `<signal.h>` (skipped when no compiler is available), so CI on macOS catches a mismatch.
- **Linux (`CGO_ENABLED=0`): `syscall.Setuid`, `Setgid`, `Setgroups` and the other set\*id calls panicked.** fakecgo sets `runtime.iscgo`, but did not provide the `syscall.cgo_libc_set*id` hooks that `runtime/cgo` provides, so these calls fell back to `runtime.doAllThreadsSyscall`, which panics with `doAllThreadsSyscall not supported with cgo enabled`. Any program importing goffi crashed on them. The hooks now call glibc, which applies the change to every thread of the process; `syscall.AllThreadsSyscall` returns `ENOTSUP`, as with real cgo. Android (Bionic) is not covered yet. Ported from [ebitengine/purego#426](https://github.com/ebitengine/purego/pull/426).
- **amd64 (`CGO_ENABLED=0`): crash when a runtime thread exits under the frame-pointer `LEAVE` epilogue.** When a goroutine exits while locked to its OS thread, `runtime.mstart` returns into fakecgo's `threadentry` with `BP` zeroed. Released Go versions (up to 1.27) restore `SP` without `BP`, so this was harmless; with the `LEAVE` epilogue the Go 1.28 development tree introduced in July 2026, the process crashed with `SIGSEGV`. `mstart` is now called through a shim that saves and restores the callee-saved registers, like `runtime/cgo`'s `crosscall`. Ported from [ebitengine/purego#486](https://github.com/ebitengine/purego/pull/486).
- **linux/arm64 (`CGO_ENABLED=0`): crash when a runtime thread exits.** `threadentry_trampoline` saved R29/R30 by hand inside the frame the assembler already sets up and overwrote the caller's saved frame pointer. When a goroutine locked to its OS thread exited, glibc's `start_thread` used the corrupted frame pointer and the process died with SIGSEGV. The manual save is gone, as in [ebitengine/purego#426](https://github.com/ebitengine/purego/pull/426). Found by the first native linux/arm64 CI run.
- **FreeBSD: binaries depended on `libpthread.so`.** That name is a development symlink to `libthr.so` (installed with `FreeBSD-clibs-dev` on systems installed from base packages), so a `CGO_ENABLED=0` binary could fail to start. The pthread symbols now come from `libthr.so.3`. Ported from [ebitengine/purego#481](https://github.com/ebitengine/purego/pull/481).
- **NetBSD (`internal/fakecgo`, not yet a supported platform): wrong `stack_t`, `pthread_mutex_t` and `pthread_cond_t` layouts.** `stack_t` had the Linux field order, so new threads never disabled the inherited signal stack ([ebitengine/purego#433](https://github.com/ebitengine/purego/pull/433)); the mutex and condition variable were zeroed 8-byte integers instead of NetBSD's structs with a magic number, so libpthread rejected them with `EINVAL`. The fakecgo trampolines are now also built on NetBSD.
- **`LoadLibrary` / `GetSymbol`: names containing a NUL byte.** On Windows `GetSymbol` panicked (deprecated `syscall.StringBytePtr`); on Linux, macOS, FreeBSD and Android the name was cut at the NUL, so a different library or symbol could be loaded. Both functions now return a `*LibraryError` wrapping `syscall.EINVAL` on every OS.
- Windows ARM64: `go test ./internal/arch/arm64` failed with `[setup failed]` because a test file imported `internal/fakecgo`, which has no Windows files.
- `internal/fakecgo`: smaller cleanups from purego — `crosscall2` on arm64 no longer calls `runtime·load_g` ([purego#456](https://github.com/ebitengine/purego/pull/456)), `x_cgo_init` keeps `pthread_attr_t` on the stack ([purego#432](https://github.com/ebitengine/purego/pull/432)), `pthread_attr_t` has the 8-byte alignment of the C type, and the Darwin mutex/cond types use `structs.HostLayout` ([purego#502](https://github.com/ebitengine/purego/pull/502)).
- **FreeBSD amd64: callbacks pointed into a data page** — `ffi/callback_amd64.s` carried `(linux || darwin) && amd64` while `ffi/callback.go` carried `(linux || darwin || freebsd) && amd64`, so on freebsd/amd64 the assembly trampoline table was never built and the `//go:linkname` placeholder variable became `ffi.callbackTrampoline`. The build succeeded, but `NewCallback` returned addresses in the data segment (`go tool nm`: `D` or `B` depending on the toolchain, not `T`). The assembly now builds on FreeBSD too.
- CI: `scripts/check-callback-trampolines.sh` links a consumer for every asm-trampoline target (linux, darwin, freebsd × amd64, arm64) and fails unless `ffi.callbackTrampoline` is a text symbol.

## [0.6.4] - 2026-09-10

### Added
- **`-tags goffi_static`** — fully static Linux amd64/arm64 binaries under `CGO_ENABLED=0` by excluding all `//go:cgo_import_dynamic` directives (`libdl`/`libc`/`libpthread`). `ffi.LoadLibrary` / `GetSymbol` return `ffi.ErrStaticBuild`. ([#74](https://github.com/go-webgpu/goffi/issues/74), [gogpu#474](https://github.com/gogpu/gogpu/issues/474), [PR #78](https://github.com/go-webgpu/goffi/pull/78))
- **Linking modes** documented in README (dynamic FFI, musl dynamic, static no-FFI)
- **`scripts/check-elf-linking.sh`** — CI/helper asserts `PT_INTERP` / `DT_NEEDED` for default vs static profiles
- **`docs/ADR-001-userspace-elf-loader.md`** — research track for optional pure-Go ELF `.so` loader (preview, not default)
- **Struct pass/return examples** — `examples/struct/` + README section covering INTEGER/SSE/sret size classes ([#58](https://github.com/go-webgpu/goffi/issues/58), [PR #69](https://github.com/go-webgpu/goffi/pull/69))

### Changed
- **Docs: avalue double-indirection** — clarify out-pointer parameter pattern (`avalue[i]` must point to a pointer variable) in README and `docs/ARCHITECTURE.md` ([#79](https://github.com/go-webgpu/goffi/issues/79), [PR #80](https://github.com/go-webgpu/goffi/pull/80))
- README: star history chart ([PR #75](https://github.com/go-webgpu/goffi/pull/75))

## [0.6.3] - 2026-08-01

### Fixed
- **ARM64: HFA return checkptr crash** — `handleHFAReturn` cast `(*[4]float64)(rvalue)` was oversized for 2-3 element HFAs (CGSize, CGPoint = 16 bytes, cast = 32 bytes). `go test -race` (checkptr) crashed with "converted pointer straddles multiple allocations". Fix: per-element writes via `unsafe.Add`. ([#67](https://github.com/go-webgpu/goffi/issues/67), reported by @jbunds)
- **ARM64: 9-16B struct return silent corruption** — `(*[2]uint64)(rvalue)` wrote 8 full bytes for the hi word even when struct was smaller than 16 bytes. Fix: `copy` with exact remaining size, matching AMD64 pattern. Proactive fix — checkptr doesn't catch this (GC pads to 16), but packed C structs could trigger corruption
- Added `TestHandleHFAReturn_Checkptr` and `TestHandleHFAReturn_Float32` unit tests

## [0.6.2] - 2026-07-22

### Fixed
- **Windows AMD64 scalar float returns** — recover `float32` and `float64` values from the XMM0 bits exposed as the second result of `syscall.SyscallN`. Go's `asmstdcall` already copies XMM0 into the second return slot — goffi was receiving but discarding it. Resolves long-standing known issue TASK-019. ([PR #65](https://github.com/go-webgpu/goffi/pull/65) by [@besmpl](https://github.com/besmpl))
- Removed "Windows float returns not captured" from README Known Limitations

## [0.6.1] - 2026-07-21

### Added
- **Android ARM64 Bionic support (guarded preview)** — Android arm64/API 29+ platform with Bionic loader, `__errno` routing, four-argument `_cgo_init` startup, TLS slot validation, and dual CGO mode support. Callbacks explicitly rejected pending physical-device thread proof. Cross-build, ABI, and ELF gates pass on NDK r29 with Go 1.25.12 and Go 1.26.5. ([PR #62](https://github.com/go-webgpu/goffi/pull/62) by [@besmpl](https://github.com/besmpl))
- **Android CI matrix** — NDK r29 cross-build and ELF dependency audits for Go 1.25.12 + Go 1.26.5 in both CGO modes
- **`docs/ANDROID.md`** — runtime ABI contract, NDK probe, callback limitation, and build instructions
- **@besmpl added as CODEOWNER** for Android paths (`*android*` across `ffi/`, `internal/dl/`, `internal/fakecgo/`, `internal/syscall/`)

### Changed
- **fakecgo naming cleanup** — all `purego_` dynamic import symbols renamed to `goffi_` across `internal/fakecgo/` (18 files). Dual copyright attribution: Ebitengine Authors + Andrey Kolkov and GoGPU Contributors. ([PR #63](https://github.com/go-webgpu/goffi/pull/63))
- **LICENSE** updated to `Andrey Kolkov and GoGPU Contributors` (matching gogpu ecosystem pattern)
- **NOTICE** file added documenting Apache-2.0 heritage of fakecgo from ebitengine/purego
- Platform count: 8 desktop targets + Android ARM64 preview (9 total)

## [0.6.0] - 2026-07-12

### Added
- **errno capture in assembly trampoline** — `CallFunction` now always captures C `errno` inside the assembly trampoline immediately after the C function returns, before the Go runtime can migrate the goroutine to a different OS thread. This is the only thread-safe window for errno capture. goffi is the first pure-Go FFI with correct errno capture on Linux. ([#60](https://github.com/go-webgpu/goffi/issues/60))
- Platform-specific errno resolution: `__errno_location` (Linux glibc/musl), `__error` (macOS/FreeBSD) via `//go:cgo_import_dynamic`

### Changed
- **BREAKING: `CallFunction` returns `(syscall.Errno, error)`** — errno is always captured and returned. Callers that don't need errno use `_, err := ffi.CallFunction(...)`. This replaces the opt-in `CallFunctionErrno` which was a pit of failure (you don't know you need errno until the function fails)
- **BREAKING: `CallFunctionContext` returns `(syscall.Errno, error)`** — same change with context support
- **BREAKING: `FunctionCaller.Execute` interface changed** — now accepts `errnoFn uintptr` parameter and returns `(cerrno uintptr, err error)`
- Removed `CallFunctionErrno` / `CallFunctionErrnoContext` (superseded by always-capture)
- Removed `FunctionCallerErrno` interface (merged into `FunctionCaller`)
- Reduced code by 429 lines (eliminated Execute/ExecuteErrno duplication)

### Migration Guide

```go
// Before (v0.5.x):
err := ffi.CallFunction(cif, fn, &result, args)

// After (v0.6.0):
errno, err := ffi.CallFunction(cif, fn, &result, args)
// Or if errno not needed:
_, err := ffi.CallFunction(cif, fn, &result, args)
```

## [0.5.6] - 2026-07-05

### Fixed
- **Critical: callback stack-move corruption** — when a C callback re-enters Go and grows the goroutine stack (`copystack`), `syscallArgs` on the goroutine stack would move but `syscallN` on g0 still held the old address, writing return values to freed memory. Fix: `syscallArgs` is now heap-allocated via `sync.Pool`, immune to `copystack`. Reverts the unsafe `//go:noescape` optimization from v0.5.4. Discovered and fixed by [@tie](https://github.com/tie) with `TestCallbackGrowStack` reproducer. ([PR #59](https://github.com/go-webgpu/goffi/pull/59))
- **sret cleanup** — simplified >16B struct return path in `call_unix.go`, removed redundant `sretBuf` variable
- **Added `TestStructReturn24B`** — end-to-end test for >16B struct return via sret hidden pointer

## [0.5.5] - 2026-06-15

### Fixed
- **Example: avalue pointer bug** — `examples/simple/main.go` passed string pointer directly as avalue instead of pointer-to-pointer on Windows/Linux path. Darwin path was correct. avalue elements must be pointers TO argument values (`unsafe.Pointer(&cstr)`), not values directly. Reported by @lkmavi on Windows 11 ARM64
- **CI: examples not verified** — added examples build check to cross-compile CI job. All `examples/*/go.mod` modules are now compiled as part of CI pipeline

## [0.5.4] - 2026-06-15

### Changed
- **Zero-allocation FFI calls** — added `//go:noescape` to `runtime_cgocall` linkname declarations, eliminating 1 heap allocation (208–248 bytes) per call on all Unix platforms. `syscallArgs` now stays on the goroutine stack. Expected 10–25% performance improvement on the hot path ([#54](https://github.com/go-webgpu/goffi/issues/54))
- **ABI-safe struct layout** — added `structs.HostLayout` (Go 1.23+) to all 8 assembly-interface structures (`syscallArgs`, `callbackArgs`, `dlopenArgs`, `dlsymArgs`, `dlerrorArgs`, `G`, `ThreadStart`). Guarantees C ABI-compatible memory layout regardless of future Go compiler optimizations ([#55](https://github.com/go-webgpu/goffi/issues/55))

## [0.5.3] - 2026-05-28

### Fixed
- **FreeBSD ARM64 build failure** — added `freebsd` to build tags in `internal/arch/arm64/call_arm64.go`, `internal/syscall/syscall_arm64.go`, `internal/syscall/syscall_arm64.s`, and `ffi/callback_arm64.s`. FreeBSD ARM64 uses identical AAPCS64 calling convention as Linux ARM64 — no code changes needed, only build tag additions. Requires same `-gcflags="github.com/go-webgpu/goffi/internal/fakecgo=-std"` workaround as FreeBSD AMD64. Closes [#52](https://github.com/go-webgpu/goffi/issues/52)
- **FreeBSD ARM64 callback trampoline** — `ffi/callback_arm64.s` was missing `freebsd` in build tags while `ffi/callback_arm64.go` (Go side) already included it, causing `NewCallback()` to silently return invalid addresses on FreeBSD ARM64

### Changed
- Platform count: 7 → 8 targets (added FreeBSD ARM64)
- CI cross-compilation check now validates all 8 platforms including `freebsd/arm64`

## [0.5.2] - 2026-05-25

### Added
- **Variadic function support** — `PrepareVariadicCallInterface(cif, convention, nfixedargs, returnType, argTypes)` enables calling C variadic functions such as `printf`, `sprintf`, and custom variadic APIs. On Apple ARM64, variadic arguments are forced onto the stack at the fixed/variadic boundary per Apple's AAPCS64 extension (differs from standard AAPCS64 used on Linux ARM64). On all other platforms the call is functionally identical to `PrepareCallInterface`. Closes [#47](https://github.com/go-webgpu/goffi/issues/47)
- **ARM64 Darwin variadic ABI** — register allocators (GP and FP) are exhausted at `nfixedargs` boundary on `GOOS=darwin`, matching Apple's `clang` and `libffi ffi_prep_cif_var()` behaviour. This fixes incorrect variadic calls on Apple Silicon (M1/M2/M3/M4) where variadic arguments were incorrectly placed in X1-X7 instead of the stack
- `cmd/variadic-test` — standalone verification program that @unxed and others can run on Apple Silicon to confirm variadic function calls produce correct results: `go run github.com/go-webgpu/goffi/cmd/variadic-test`
- E2E variadic tests (`ffi/variadic_e2e_test.go`) — two gcc-compiled test functions (`sum_variadic`, `variadic_two_fixed`) exercised on Linux, macOS, FreeBSD, and Windows (amd64 + arm64) where gcc is available

## [0.5.1] - 2026-05-13

### Fixed
- **AMD64: struct-by-value argument passing** — structs passed as arguments were sent as raw pointers instead of their bytes. Now correctly handles ≤8B (single eightbyte, INTEGER/SSE classification), 9-16B (two eightbytes classified independently), and >16B (MEMORY class, copied directly to stack bypassing registers). Follows System V AMD64 ABI §3.2.3. ([#33](https://github.com/go-webgpu/goffi/issues/33))
- **AMD64 Windows: struct argument passing** — structs of exactly 1, 2, 4, or 8 bytes are now passed by value per Win64 ABI, not by pointer
- **Race detector compatibility** — replaced direct `uintptr→unsafe.Pointer` casts with double-indirection pattern (Go proposal [#58625](https://github.com/golang/go/issues/58625)) in callback dispatch and return handling. `CGO_ENABLED=1 go test -race` now passes cleanly
- **Classification: >16B structs** — `classifyArgumentAMD64` now correctly returns zero register usage for MEMORY class structs (previously claimed GP registers)
- **Classification: mixed eightbyte** — per-eightbyte SSE/INTEGER classification now walks all members with INTEGER-wins merge rule per System V ABI
- **Deprecated `reflect.Ptr`** — replaced with `reflect.Pointer` in callback validation (PR [#38](https://github.com/go-webgpu/goffi/pull/38), flagged by golangci-lint v2.12.1)
- **AMD64: 9-16B struct return via XMM registers** — structs like `{float64, float64}` (NSPoint, NSSize, CGPoint, CGSize) now correctly return via XMM0:XMM1 per System V ABI. Previously misclassified as sret (hidden pointer), producing corrupted values on macOS Intel. Four return modes now supported: RAX:RDX, RAX:XMM0, XMM0:RAX, XMM0:XMM1 (TASK-045)

### Added
- `CGO_ENABLED=1` support ([#13](https://github.com/go-webgpu/goffi/issues/13), PR [#37](https://github.com/go-webgpu/goffi/pull/37) by [@jiyeyuran](https://github.com/jiyeyuran)) — goffi now builds and tests under both `CGO_ENABLED=0` (fakecgo) and `CGO_ENABLED=1` (real `runtime/cgo`). Enables race detector, coexistence with CGO libraries (gocv, database drivers, etc.), and resolves [#22](https://github.com/go-webgpu/goffi/issues/22) duplicate symbol conflict as alternative workaround
- C-thread callback test — `TestCallback_FromCThread` verifies `NewCallback` works when invoked from a `pthread_create`-spawned C thread under both CGO modes
- Unit tests for struct argument classification and value packing (25 test cases)
- **End-to-end struct argument tests** — `ffi/struct_e2e_test.go` compiles a C test library (`testdata/structtest.c`) via gcc at test time and validates 5 struct passing scenarios: ≤8B integer pair (issue #33 repro), ≤8B float pair (SSE), 16B two-eightbyte, >16B MEMORY class, and struct+scalar mixed arguments. Runs on Linux/macOS/FreeBSD/Windows where gcc is available; skipped gracefully elsewhere
- **Callback struct argument support** ([#41](https://github.com/go-webgpu/goffi/issues/41), PR [#42](https://github.com/go-webgpu/goffi/pull/42) by [@pekim](https://github.com/pekim)) — callbacks (C→Go) now accept struct arguments on AMD64 Unix. All three size classes: ≤8B (INTEGER/SSE), 9-16B (two-eightbyte), >16B (MEMORY class from stack). Includes reflect-based ABI classification, nested struct support in `isStructAllFloats`, e2e tests with gcc-compiled C callback wrappers
- **End-to-end callback struct tests** — 5 callback scenarios with C functions that construct structs and pass them by value to Go callbacks

## [0.5.0] - 2026-03-29

### Added
- **Windows ARM64 (Snapdragon X) support** — extended AAPCS64 ARM64 implementation to Windows via build tag changes. Uses `runtime.cgocall` (free on Windows without fakecgo). Tested on Samsung Galaxy Book 4 Edge with Snapdragon X Elite ([#31](https://github.com/go-webgpu/goffi/issues/31))
- **FreeBSD amd64 support** — added `internal/dl/dl_freebsd.go` and `dl_freebsd_nocgo.go` for `libc.so.7` dynamic loading. FreeBSD uses identical System V ABI as Linux. Requires `-gcflags="github.com/go-webgpu/goffi/internal/fakecgo=-std"` for `CGO_ENABLED=0` builds
- **CI cross-compilation check** — new job validates all 7 supported platforms compile correctly (linux/darwin/windows × amd64 + arm64 + freebsd/amd64)

### Changed
- Renamed ARM64 files to drop misleading "unix" suffix: `call_unix.go` → `call_arm64.go`, `syscall_unix_arm64.go/s` → `syscall_arm64.go/s`
- Extended `ffi/dl_windows.go` and `ffi/callback_windows.go` from `windows && amd64` to `windows` (all architectures)
- Extended 15+ build tags to include `freebsd` alongside `linux || darwin`

## [0.4.2] - 2026-03-03

### Fixed
- **Unix: duplicate symbol conflict with purego** — added build tag `nofakecgo` to disable goffi's internal fakecgo for projects that already provide `_cgo_init` and related runtime symbols (e.g., via purego). Build with `go build -tags nofakecgo` when using both libraries with `CGO_ENABLED=0` ([#22](https://github.com/go-webgpu/goffi/issues/22))

### Changed
- README: replaced static coverage badge with dynamic Codecov badge
- README: added purego compatibility workaround to Known Limitations

### Added
- Unit tests for `types` package: `RuntimeEnvironment`, `DefaultConvention`, type descriptors, constants
- Unit tests for `internal/arch/amd64`: `align`, `classifyReturnAMD64`, `classifyArgumentAMD64`, `handleReturn` (17 sub-cases)
- Overall test coverage increased from 75% to 89% (`-coverpkg=./...`)

## [0.4.1] - 2026-03-02

### Fixed
- **Float32 argument encoding bug** — used `math.Float32bits` instead of widening to float64, which corrupted the lower 32 bits in XMM registers ([#19](https://github.com/go-webgpu/goffi/issues/19))
- **AMD64 Unix: stack spill for arguments 7+** — arguments beyond the 6 GP registers (RDI..R9) are now correctly pushed onto the stack before CALL. Previously they were silently dropped ([#19](https://github.com/go-webgpu/goffi/issues/19))
- **ARM64 Unix: stack spill for arguments 9+** — arguments beyond the 8 GP registers (X0-X7) are now correctly pushed onto the stack before BL
- **AMD64 struct return 9-16 bytes** — return values in the RAX+RDX register pair are now correctly assembled into the output buffer
- **AMD64 sret hidden pointer** — structs larger than 16 bytes now inject a caller-allocated buffer pointer as the first argument (RDI), matching System V AMD64 ABI
- **ARM64 HFA stack spill** — when a Homogeneous Floating-point Aggregate doesn't fit in the remaining FP registers, the entire HFA is correctly spilled to the stack per AAPCS64
- **runtime.KeepAlive added after FFI calls** — prevents GC from collecting argument pointers during C function execution

### Added
- **Overflow detection** — `PrepareCallInterface` now returns `ErrTooManyArguments` when argument count exceeds platform capacity (15 args max: 6 GP + 9 stack on AMD64, 8 GP + 7 stack on ARM64)
- Regression tests: `TestWindowsStackArguments` (CreateFileA, 7 args), `TestWindowsStackArgumentsFileIO` (CreateFileA+WriteFile+ReadFile, data integrity), `TestWindowsStackArguments10Args` (CreateProcessA, 10 args with exit code verification), `TestFloat32ArgEncoding` (modff), `TestOverflowDetection` (20 args), `TestUnixStackSpill7Args` (snprintf, 7 args)

### Removed
- Dead `callUnix64` assembly experiment from `call_unix.s`

### Known Limitations
- **Windows: float return values from XMM0 not captured** — `syscall.SyscallN` only returns RAX. Workaround: reinterpret integer return bits if function returns float via RAX

## [0.4.0] - 2026-02-27

### Added
- **crosscall2 integration for C-thread callback support** ([#16](https://github.com/go-webgpu/goffi/issues/16))
  - Callback dispatchers now route through `crosscall2 → runtime·load_g → runtime·cgocallback`
  - Supports callbacks from both Go-managed threads and C-library-created threads
  - Fixes crashes when C libraries invoke callbacks from internal threads (G = nil)
  - Likely fixes gogpu#89 (blank Metal window on ARM64 macOS)
  - `callbackWrap_call` closure variable for ABIInternal function pointer reference from assembly
  - Uses `go_asm.h` auto-generated constants for `callbackArgs` struct offsets
  - ARM64: paired load/store instructions (FSTPD/STP) for efficient register saving
  - AMD64: `PUSH_REGS_HOST_TO_ABI0` / `POP_REGS_HOST_TO_ABI0` for proper ABI transition

### Fixed
- **fakecgo trampoline register bugs** (synced with purego v0.10.0)
  - ARM64: R26 (callee-saved) → R9 (volatile), R2 (argument) → R9 (volatile)
  - ARM64: `threadentry` now saves/restores callee-saved registers (R19-R28, F8-F15)
  - AMD64: DX (3rd arg register) → R11 (volatile), CX (4th arg register) → R11 (volatile)
  - AMD64: BX (callee-saved) → R11 in `setg` and `call5`
  - AMD64: `notify`/`bindm` trampolines use JMP (tail call) instead of CALL+RET
  - AMD64: `threadentry` uses `PUSH_REGS_HOST_TO_ABI0` for proper ABI transition

### Removed
- crosscall2 bypass warnings from assembly and Go source comments (no longer applicable)

### Technical Details
- `crosscall2` is the Go runtime's entry point for C→Go transitions
- It calls `runtime·load_g` to set up the goroutine pointer, then `runtime·cgocallback`
- This chain is essential for callbacks arriving on C-created threads where G = nil
- The `callbackWrap_call` closure pattern is the canonical workaround for referencing
  ABIInternal function pointers from assembly outside the runtime package
- Go 1.26 confirmed: crosscall2 API unchanged, cgo ~30% faster

## [0.3.9] - 2026-02-18

### Fixed
- **ARM64 callback trampoline: BL overwrites LR** (Critical, [#15](https://github.com/go-webgpu/goffi/issues/15))
  - `BL` (Branch-with-Link) was destroying C caller's return address in LR register
  - Rewrote all 2000 trampoline entries to `MOVD $index, R12` + `B` (Branch without Link)
  - Matches Go runtime (`zcallback_windows_arm64.s`) and purego (`zcallback_arm64.s`) patterns
  - New dispatcher saves/restores R27 (callee-saved, used by Go assembler) and R30 (LR)
  - 176-byte stack frame, 16-byte aligned per AAPCS64
  - `entrySize` comment updated: `MOVD (4 bytes) + B (4 bytes) = 8 bytes`

- **Callback assembly symbol collision with purego** ([#15](https://github.com/go-webgpu/goffi/issues/15))
  - Global symbols `callbackasm`/`callbackasm1` conflicted with purego when linked together
  - Renamed to package-scoped middot symbols (`·callbackTrampoline`/`·callbackDispatcher`)
  - At link time these become `github.com/go-webgpu/goffi/ffi.callbackTrampoline` — no collision
  - Go variable/function names updated for consistency:
    - `callbackasmAddr` → `trampolineEntryAddr`
    - `callbackasmABI0` → `trampolineBaseAddr`

### Known Limitations
- **Callback dispatcher bypasses crosscall2** ([#16](https://github.com/go-webgpu/goffi/issues/16))
  - Callbacks work correctly on Go-managed threads (primary WebGPU use case)
  - Callbacks on C-library-created threads will crash (G = nil)
  - Planned fix: crosscall2 integration in v0.4.0

### Planned
- See [ROADMAP.md](ROADMAP.md) for upcoming features

## [0.3.8] - 2026-01-24

### Fixed
- **CGO_ENABLED=1 build error handling** ([gogpu/wgpu#43](https://github.com/gogpu/wgpu/issues/43))
  - Users on Linux/macOS with gcc/clang installed got confusing linker errors
  - Root cause: Assembly files compiled under CGO=1 but referenced undefined symbols
  - Solution: Enterprise-grade error handling with compile-time + runtime guards

### Added
- **Compile-time CGO detection** with descriptive error identifier
  - `undefined: GOFFI_REQUIRES_CGO_ENABLED_0` - immediately clear what's wrong
  - Godoc comment in `cgo_unsupported.go` with full instructions
  - Runtime panic fallback with detailed fix instructions

- **Requirements section in README.md**
  - Clear documentation that `CGO_ENABLED=0` is required
  - Three options for setting CGO_ENABLED
  - Explanation of why this is needed (cgo_import_dynamic mechanism)

### Changed
- `internal/dl/dl_stubs_unix.s` - Added `!cgo` build constraint
- `internal/dl/dl_wrappers_unix.s` - Added `!cgo` build constraint
- `internal/dl/dl_stubs_arm64.s` - Added `!cgo` build constraint
- `internal/dl/dl_wrappers_arm64.s` - Added `!cgo` build constraint
- `ffi/dl_unix.go` - Added `!cgo` build constraint
- `ffi/dl_darwin.go` - Added `!cgo` build constraint

### Technical Details
- goffi uses `cgo_import_dynamic` for dynamic library loading without CGO
- This mechanism only works when `CGO_ENABLED=0`
- On Linux/macOS with C compiler installed, Go defaults to `CGO_ENABLED=1`
- New error handling provides clear guidance instead of cryptic linker errors

## [0.3.7] - 2026-01-03

### Added
- **ARM64 Darwin comprehensive support** (PR #9 by @ppoage)
  - Tested on Apple Silicon M3 Pro (64 ns/op benchmark)
  - Nested struct handling via `placeStructRegisters()`
  - Mixed int/float struct support via `countStructRegUsage()`
  - `ensureStructLayout()` for auto-computing size/alignment
  - Assembly shim (`abi_capture_test.s`) for ABI verification
  - Comprehensive darwin ObjC tests (747 lines)
  - Struct argument tests (537 lines)

- **r2 (X1) return for 9-16 byte struct returns**
  - `Call8Float` now returns both X0 and X1
  - Fixes struct returns between 9-16 bytes on ARM64

- **uint64 bit patterns for float registers**
  - Cleaner handling of mixed float32/float64 arguments
  - `fpr [8]uint64` instead of `fpr [8]float64`

### Fixed
- **BenchmarkGoffiStringOutput segfault on darwin**
  - Pointer argument now correctly passed as `unsafe.Pointer(&strPtr)`
  - Follows documented API: args contains pointers to argument storage

### Changed
- `internal/syscall/syscall_unix_arm64.go`
  - `Call8Float` signature: `(r1, r2 uintptr, fret [4]uint64)`
  - Float registers now use raw bit patterns (uint64)

- `internal/arch/arm64/classification.go`
  - `isHomogeneousFloatAggregate` now walks nested structs
  - Returns element kind for proper HFA detection

- `internal/arch/arm64/implementation.go`
  - `handleReturn` accepts both retLo and retHi
  - `handleHFAReturn` uses bit patterns for correct float32/float64

### Contributors
- @ppoage - ARM64 Darwin fixes, ObjC tests, assembly shim

## [0.3.6] - 2025-12-29

### Fixed
- **ARM64 HFA (Homogeneous Floating-point Aggregate) returns** (Critical)
  - NSRect (4 × float64) returned zeros on Apple Silicon ([gogpu#24](https://github.com/gogpu/gogpu/issues/24))
  - Root cause: Assembly only saved D0-D1, HFA needs D0-D3
  - Solution: Save all 4 float registers (D0-D3) for HFA returns
  - Affects Objective-C runtime calls on macOS ARM64 (Apple Silicon M1/M2/M3/M4)

- **ARM64 large struct return via X8 (sret)** (Critical)
  - Non-HFA structs >16 bytes returned via implicit pointer in X8
  - Root cause: X8 register never loaded before function call
  - Solution: Load rvalue pointer into X8 for sret calls

### Added
- `ReturnHFA2`, `ReturnHFA3`, `ReturnHFA4` return flag constants
- `handleHFAReturn` function for processing HFA struct returns
- `classifyReturnARM64` now detects HFA structs (1-4 floats/doubles)
- Unit tests for ARM64 HFA classification

### Changed
- `internal/syscall/syscall_unix_arm64.go`
  - Added fr1-fr4 fields for D0-D3 float returns
  - Added r8 field for X8 sret pointer
  - Updated `Call8Float` signature: accepts r8, returns [4]float64

- `internal/syscall/syscall_unix_arm64.s`
  - Load X8 from r8 field (offset 184) before function call
  - Save D0-D3 to fr1-fr4 (offsets 152-176) after call
  - Fixed offsets: was incorrectly saving to input arg offsets

- `internal/arch/arm64/implementation.go`
  - `handleReturn` now accepts fret [4]float64 for HFA
  - Fixed sret handling: do nothing (callee writes directly via X8)

- `internal/arch/arm64/call_unix.go`
  - Pass rvalue as r8 for ReturnViaPointer calls
  - Pass full fret [4]float64 to handleReturn

### Technical Details
- AAPCS64 (ARM64 ABI): HFA structs with 1-4 same-type floats return in D0-D3
- AAPCS64: Large non-HFA structs (>16 bytes) return via hidden pointer in X8
- NSRect = CGRect = 4 × float64 = 32 bytes = HFA (returns in D0-D3)
- Fixes blank window issue on macOS ARM64 (GPU window size was 0×0)

## [0.3.5] - 2025-12-27

### Fixed
- **Windows stack arguments not implemented** (Critical)
  - Functions with >4 arguments caused `panic: stack arguments not implemented`
  - Win64 ABI: first 4 args in registers (RCX/RDX/R8/R9), args 5+ on stack
  - Solution: Use `syscall.SyscallN` with variadic args for unlimited argument support
  - Affected Vulkan functions: `vkCreateGraphicsPipelines` (6 args), `vkCmdBindVertexBuffers` (5 args), etc.
  - Reported via go-webgpu/wgpu project

### Changed
- **Simplified Windows FFI** - removed intermediate syscall wrapper
  - Removed: `internal/syscall/syscall_windows_amd64.go` (no longer needed)
  - `call_windows.go` now calls `syscall.SyscallN` directly with `args...`
  - Cleaner code, fewer indirections

### Technical Details
- `syscall.SyscallN(fn, args...)` supports up to 15+ arguments
- Handles both register (1-4) and stack (5+) arguments automatically
- Same approach used by purego for Windows FFI

## [0.3.4] - 2025-12-27

### Fixed
- **Windows stack overflow on Vulkan API calls** (Critical)
  - `callWin64` assembly used `NOSPLIT, $32` which prevented stack growth
  - When calling C functions needing significant stack (Vulkan drivers), caused `STACK_OVERFLOW` (Exception 0xc00000fd)
  - Solution: Replace direct assembly with `syscall.SyscallN` (Go runtime's asmstdcall)
  - This matches purego's proven approach for Windows FFI
  - Reported via go-webgpu/wgpu project

### Changed
- **Windows FFI architecture** - Enterprise-grade refactoring
  - Removed: `internal/arch/amd64/call_windows.s` (direct assembly)
  - Added: `internal/syscall/syscall_windows_amd64.go` (SyscallN wrapper)
  - Uses Go runtime's built-in stack management via `syscall.SyscallN`
  - Proper shadow space and stack alignment handled by Go runtime

### Technical Details
- Win64 ABI: First 4 args in RCX/RDX/R8/R9 (or XMM0-3 for floats)
- `syscall.SyscallN` internally uses `cgocall(asmstdcallAddr, ...)`
- Go runtime allocates proper stack and handles preemption/GC
- Float return values not captured (known limitation, matches purego)

## [0.3.3] - 2025-12-24

### Fixed
- **PointerType argument passing bug** ([#4](https://github.com/go-webgpu/goffi/issues/4))
  - PointerType was passing address instead of value
  - Now correctly dereferences: `*(*uintptr)(avalue[idx])` instead of `uintptr(avalue[idx])`
  - Fixed in all three Execute implementations:
    - `internal/arch/arm64/call_unix.go`
    - `internal/arch/amd64/call_unix.go`
    - `internal/arch/amd64/call_windows.go`
  - Added missing SInt8/UInt8/SInt16/UInt16 type handling in AMD64 Unix
  - Fixed float32 handling in Windows (was treating as float64)
  - Reported by go-webgpu project via GitHub Issue #4

### Added
- **Regression tests** for argument passing
  - `TestPointerArgumentPassing` - strlen-based test for PointerType (Issue #4)
  - `TestIntegerArgumentTypes` - abs-based test for integer types
  - Both tests use documented API pattern: `[]unsafe.Pointer{unsafe.Pointer(&arg)}`

### Technical Details
- API contract (ffi.go line 43): `avalue` contains pointers TO argument values
- For PointerType: pass `unsafe.Pointer(&ptr)`, not `ptr` directly
- Tests now correctly use documented pattern, preventing future regressions

## [0.3.2] - 2025-12-23

### Fixed
- **ARM64 HFA (Homogeneous Floating-point Aggregate) classification bug**
  - HFA structs (e.g., NSRect with 4 doubles) were incorrectly passed by reference
  - Now correctly passed in floating-point registers D0-D7 per AAPCS64 ABI
  - Fix: Check HFA status before struct size in `classifyArgumentARM64()`
  - Reported via go-webgpu/webgpu macOS ARM64 testing

### Technical Details
- AAPCS64 requires HFA detection before size-based classification
- Example: `NSRect` (4 × float64 = 32 bytes) is HFA → uses D0-D3, not reference
- Affects Objective-C runtime calls on Apple Silicon (M1/M2/M3/M4)

## [0.3.1] - 2025-11-28

### Fixed
- **ARM64 build constraints** for dynamic library loading functions
  - `dl_unix.go`: Added ARM64 support (`linux && (amd64 || arm64)`)
  - `dl_darwin.go`: Added ARM64 support (`darwin && (amd64 || arm64)`)
  - `stubs/caller.go`: Exclude ARM64 from stubs (`!amd64 && !arm64`)
  - Fixes `undefined: ffi.LoadLibrary` on ARM64 platforms
  - Reported by go-webgpu project

## [0.3.0] - 2025-11-28

### Added
- **ARM64 architecture support** (AAPCS64 ABI for Linux and macOS)
  - `internal/arch/arm64/` - Complete ARM64 implementation
  - `internal/syscall/syscall_unix_arm64.s` - ARM64 assembly for FFI calls
  - `ffi/callback_arm64.go` + `ffi/callback_arm64.s` - 2000-entry callback trampolines
  - X0-X7 integer registers, D0-D7 floating-point registers
  - Homogeneous Floating-point Aggregate (HFA) detection
  - Cross-compile verified: `GOOS=linux/darwin GOARCH=arm64`
- **Pre-release script improvements** for ARM64 and cross-platform builds

### Platform Support
- ✅ Linux AMD64 (System V ABI)
- ✅ Windows AMD64 (Win64 ABI)
- ✅ macOS AMD64 (System V ABI)
- 🟡 Linux ARM64 (AAPCS64 ABI) - cross-compile verified, hardware testing pending
- 🟡 macOS ARM64 (AAPCS64 ABI) - cross-compile verified, hardware testing pending

### Note
ARM64 support is feature-complete but awaiting real hardware testing. Cross-compilation
verified on all platforms. Use with caution on production ARM64 systems until v0.3.1.

## [0.2.1] - 2025-11-27

### Fixed
- **Windows callback ABI**: Use `syscall.NewCallback` for proper Win64 ABI compliance
  - Windows callbacks now use the official Go syscall mechanism
  - Resolves ABI mismatch issues with native Windows calling convention

### Documentation
- **SEH limitation documented**: C++ exceptions crash the program on Windows
  - This is a Go runtime limitation ([#12516](https://github.com/golang/go/issues/12516))
  - Affects both CGO and goffi equally
  - Fix planned for Go 1.26 ([#58542](https://github.com/golang/go/issues/58542))

## [0.2.0] - 2025-11-27

### Added
- **Callback support** for C-to-Go function calls (`NewCallback` API)
  - `NewCallback(fn any) uintptr` - Register Go function as C callback
  - Pre-compiled trampoline table with 2000 entries
  - Thread-safe callback registry with mutex protection
  - Reflection-based argument and return value marshaling
  - System V AMD64 ABI compatibility (Linux, macOS)
  - Win64 ABI compatibility (Windows)
  - **Files**:
    - `ffi/callback.go` - Core callback implementation
    - `ffi/callback_amd64.s` - Assembly trampolines (2000 entries)
    - `ffi/callback_test.go` - Comprehensive test suite
  - **Supported argument types**:
    - Integers: int, int8, int16, int32, int64
    - Unsigned: uint, uint8, uint16, uint32, uint64, uintptr
    - Floats: float32, float64
    - Pointers: *T, unsafe.Pointer
    - Boolean: bool
  - **Return types**: All above types + void (no return)
  - **Tests**: 20 comprehensive tests covering all scenarios

### Changed
- **Roadmap updated**: Callbacks moved from v0.5.0 to v0.2.0
- Builder pattern API moved to v0.3.0

### Use Case: WebGPU Async Operations
```go
// Create callback for wgpuInstanceRequestAdapter
cb := ffi.NewCallback(func(status int, adapter uintptr, msg uintptr, ud uintptr) {
    result := (*adapterResult)(unsafe.Pointer(ud))
    result.status = status
    result.adapter = adapter
    close(result.done)
})

// Pass to C function
ffi.CallFunction(&cif, wgpuRequestAdapter, nil,
    []unsafe.Pointer{&instance, &opts, &cb, &userdata})
```

### Known Limitations

**Callback-specific:**
- Maximum 2000 callbacks per process (memory never released)
- Complex types (string, slice, map, chan, interface) not supported as arguments
- Callbacks must have at most one return value

**Windows SEH (Go runtime limitation):**
- C++ exceptions crash the program on Windows ([Go #12516](https://github.com/golang/go/issues/12516))
- Affects Rust libraries with `panic=unwind` (default), including wgpu-native
- **This is NOT goffi-specific** - CGO has the same issue
- Workaround: Build native libraries with `panic=abort` or use Linux/macOS
- Fix planned for **Go 1.26** ([#58542](https://github.com/golang/go/issues/58542))

## [0.1.1] - 2025-11-18

### Added
- **macOS AMD64 support** via System V ABI shared implementation
  - Shared `call_unix.s` assembly for Linux and macOS (identical System V ABI)
  - Platform-specific dynamic library constants (RTLD_GLOBAL: 0x8 on macOS vs 0x100 on Linux)
  - Complete `dl_darwin.go` implementation with LoadLibrary/GetSymbol/FreeLibrary
  - `internal/dl/` Unix implementation shared between platforms
  - `fakecgo` support extended to macOS
- **Thread safety documentation** in `ffi/ffi.go`
  - Documented concurrent access patterns
  - Clarified race detector limitation for zero-CGO libraries

### Changed
- **CI/CD improvements** for cross-platform testing
  - Added `macos-13` runner (Intel AMD64) to test matrix
  - Fixed coverage calculation (test specific packages instead of all files)
  - Explicit `CGO_ENABLED=0` environment variable in all jobs
  - Coverage restored from 28-56% (diluted) to **87.1%** (accurate)
- **Architecture refactoring** for better code organization
  - Renamed `call_linux.s` → `call_unix.s` with `(linux || darwin)` build tags
  - Renamed `syscall_linux_amd64.*` → `syscall_unix_amd64.*` for shared Unix code
  - Split platform-specific constants into `dl_linux.go` and `dl_darwin.go`
  - Shared implementation in `dl_unix.go` for both Unix platforms

### Fixed
- Linter exclusions for assembly-called functions and FFI unsafe.Pointer usage
- Build constraints compatibility with fakecgo `!cgo` tag across all platforms
- CI coverage calculation methodology (test only main packages: `./ffi ./types`)

### Platform Support
- ✅ Linux AMD64 (System V ABI) - **FULLY SUPPORTED**
- ✅ Windows AMD64 (Win64 ABI) - **FULLY SUPPORTED**
- ✅ macOS AMD64 (System V ABI) - **NEWLY ADDED**
- 🟡 ARM64 (AAPCS64 ABI) - In development for v0.3.0

### Infrastructure
- All 3 platforms tested in CI/CD (ubuntu-latest, windows-latest, macos-13)
- Quality gate: 70% minimum coverage threshold (current: 87.1%)
- Benchmark validation: FFI overhead < 200ns threshold

## [0.1.0] - 2025-11-17

### Added
- **Professional typed error system** following Go 2025 best practices
  - `InvalidCallInterfaceError`: Detailed CIF preparation errors with field, reason, and index
  - `LibraryError`: Dynamic library operation errors with operation type and underlying cause
  - `CallingConventionError`: Unsupported calling convention errors with platform info
  - `TypeValidationError`: Type descriptor validation errors with kind and index
  - `UnsupportedPlatformError`: Platform not supported errors with OS/Arch details
- **Context support** for cancellation and timeouts (`CallFunctionContext`)
- `DefaultConvention()` helper function for automatic platform detection
- `types.DefaultCall` constant for simplified cross-platform code
- `FreeLibrary()` implementation on all platforms (Windows + Linux)
- Comprehensive error handling with `errors.As()` and `errors.Is()` support
- **Comprehensive benchmarks** (CRITICAL milestone!)
  - `BenchmarkGoffiOverhead`: 88.09 ns/op (empty function)
  - `BenchmarkGoffiIntArgs`: 113.9 ns/op (integer arguments)
  - `BenchmarkGoffiStringOutput`: 97.81 ns/op (string processing)
  - `BenchmarkDirectGo`: 0.21 ns/op (baseline)
  - See [docs/PERFORMANCE.md](docs/PERFORMANCE.md) for complete analysis

### Changed
- **BREAKING**: Removed redundant `argCount` parameter from `PrepareCallInterface`
  - Old: `PrepareCallInterface(cif, convention, argCount, returnType, argTypes)`
  - New: `PrepareCallInterface(cif, convention, returnType, argTypes)`
  - Migration: Simply remove the `argCount` parameter - it's now calculated automatically
- Improved error messages with specific context (field names, indices, reasons)
- Enhanced documentation with godoc examples for all public APIs

### Fixed
- Resource leaks: Added `FreeLibrary()` to properly clean up loaded libraries
- Linter warnings: Added `//nolint` annotations for assembly-called functions

### Documentation
- Added comprehensive package documentation with usage examples
- Documented all exported functions with parameters, returns, and examples
- Added safety guidelines for `unsafe.Pointer` usage
- Created API audit documentation
- **NEW**: [docs/PERFORMANCE.md](docs/PERFORMANCE.md) - 650+ lines comprehensive performance guide
- **NEW**: [ROADMAP.md](ROADMAP.md) - Development roadmap to v1.0.0
- **NEW**: [CONTRIBUTING.md](CONTRIBUTING.md) - Contribution guidelines
- **NEW**: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) - Community standards
- **NEW**: [SECURITY.md](SECURITY.md) - Security policy and best practices

### Testing
- Achieved **89.1% test coverage** (exceeding 80% target)
- Added 23 comprehensive test functions with 50+ test scenarios
- Tested all error types with `errors.As()` and `errors.Is()`
- Platform-specific tests for Windows and Linux
- Context cancellation and timeout tests
- **NEW**: Benchmark suite with 8 benchmarks (overhead, types, performance)

### Infrastructure
- **NEW**: `.github/CODEOWNERS` - Code ownership (@kolkov)
- **NEW**: `.github/workflows/ci.yml` - Comprehensive CI/CD (lint, format, test, benchmarks, coverage)
- **NEW**: `.codecov.yml` - Codecov configuration (70% target)
- **NEW**: `scripts/pre-release-check.sh` - Pre-release validation script

### Performance
- **FFI Overhead**: 88-114 ns/op (BETTER than estimated 230ns!)
- **Verdict**: ✅ **Excellent for WebGPU** (< 5% overhead for GPU operations)
- **Comparison**: Competitive with CGO (~200-250ns) and purego (~150-200ns)

---

## Migration Guide: v0.1.0 → v0.1.1

### No Breaking Changes

Version 0.1.1 is fully backward compatible with 0.1.0. All existing code will continue to work without modifications.

### What's New

**macOS AMD64 Support** - If you were previously targeting only Linux/Windows, you can now add macOS to your build targets:

```bash
# Build for macOS
GOOS=darwin GOARCH=amd64 go build ./...

# Your existing code works unchanged
handle, _ := ffi.LoadLibrary("libc.dylib")  # macOS system library
```

**Thread Safety Documentation** - Review new concurrency guidelines in package documentation.

---

## Migration Guide: Earlier Versions → v0.1.0

### Breaking Changes (from pre-v0.1.0)

#### 1. PrepareCallInterface Signature Change

**Old code:**
```go
err := ffi.PrepareCallInterface(
    &cif,
    types.WindowsCallingConvention,
    2,  // ❌ argCount parameter removed
    types.SInt32TypeDescriptor,
    []*types.TypeDescriptor{
        types.PointerTypeDescriptor,
        types.SInt32TypeDescriptor,
    },
)
```

**New code:**
```go
err := ffi.PrepareCallInterface(
    &cif,
    types.DefaultCall,  // ✅ Use DefaultCall for cross-platform
    types.SInt32TypeDescriptor,
    []*types.TypeDescriptor{
        types.PointerTypeDescriptor,
        types.SInt32TypeDescriptor,
    },
)
```

### Recommended Updates (Non-Breaking)

#### 1. Use DefaultCall for Cross-Platform Code

**Old:**
```go
var convention types.CallingConvention
if runtime.GOOS == "windows" {
    convention = types.WindowsCallingConvention
} else {
    convention = types.UnixCallingConvention
}
```

**New:**
```go
convention := types.DefaultCall  // Automatically resolves to platform convention
```

#### 2. Add Resource Cleanup with FreeLibrary

**Old:**
```go
handle, err := ffi.LoadLibrary("mylib.dll")
if err != nil {
    return err
}
// ❌ Library never freed - resource leak!
```

**New:**
```go
handle, err := ffi.LoadLibrary("mylib.dll")
if err != nil {
    return err
}
defer ffi.FreeLibrary(handle)  // ✅ Proper cleanup
```

#### 3. Use Context for Cancellation

**Old:**
```go
err := ffi.CallFunction(&cif, funcPtr, &result, args)
```

**New (with timeout):**
```go
ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
defer cancel()

err := ffi.CallFunctionContext(ctx, &cif, funcPtr, &result, args)
if err == context.DeadlineExceeded {
    // Handle timeout
}
```

#### 4. Use Typed Errors for Better Error Handling

**Old:**
```go
if err != nil {
    log.Fatal(err)  // Generic error handling
}
```

**New:**
```go
var libErr *ffi.LibraryError
if errors.As(err, &libErr) {
    fmt.Printf("Failed to %s %q: %v\n", libErr.Operation, libErr.Name, libErr.Err)
}

var icErr *ffi.InvalidCallInterfaceError
if errors.As(err, &icErr) {
    if icErr.Index >= 0 {
        fmt.Printf("Argument %d failed: %s\n", icErr.Index, icErr.Reason)
    }
}
```

---

## Release Notes: v0.1.0

### What's New

**Zero-Dependency FFI** - Pure Go implementation without CGO, enabling:
- WebGPU access through wgpu-native
- Cross-platform graphics programming
- High-performance GPU operations

**Professional Error Handling** - Go 2025 best practices:
- Structured errors with context (field, index, reason)
- Type-safe error checking with `errors.As()`
- Better debugging with detailed error messages

**Simplified API** - Reduced boilerplate:
- Automatic argument counting
- Platform auto-detection with `DefaultCall`
- Resource cleanup with `FreeLibrary()`
- Context support for timeouts/cancellation

**High Quality** - Production-ready:
- 89.1% test coverage
- 0 linter issues
- Comprehensive documentation
- Professional error messages

### Performance

- ~50-60ns overhead per call
- 0 allocations for most operations
- Hand-optimized assembly for each platform
- Suitable for real-time graphics (60 FPS+)

### Known Limitations

**Critical** (affects functionality):
- **Variadic functions NOT supported** (`printf`, `sprintf`, etc.)
  - Win64 requires float→GP register duplication
  - System V requires `AL` register = SSE count
  - Workaround: Use non-variadic wrappers
  - Planned: v0.5.0

**Important** (platform-specific):
- **Struct packing** follows System V ABI only
  - Windows `#pragma pack` directives NOT honored
  - MSVC alignment may differ from GCC/Clang
  - Workaround: Manually specify `Size`/`Alignment`
  - Planned: v0.2.0 (platform-specific rules)

**Architectural**:
- **Composite types** (structs) require manual initialization via `PrepareCallInterface`
- **Cannot interrupt** C functions mid-execution (use `CallFunctionContext` for timeouts)
- **Limited to amd64** architecture (ARM64 in development for v0.3.0)
- **No bitfields** in structs (manual bit manipulation required)
- **Race detector not supported** - Race detection requires CGO_ENABLED=1, which conflicts with our fakecgo (!cgo build tag). This is a fundamental limitation of zero-CGO libraries. Manual testing possible with real C runtime.

**Performance** (BENCHMARKED in v0.1.0):
- **Measured 88-114 ns/op** FFI overhead (better than estimated 230ns!)
- **< 5% overhead** for WebGPU operations (GPU calls are 1-100µs)
- Acceptable for: WebGPU, system calls, I/O operations, GPU computing
- NOT recommended for: Tight loops (>100K calls/sec), hot-path math libraries
- See [docs/PERFORMANCE.md](docs/PERFORMANCE.md) for complete analysis

### Roadmap

See [ROADMAP.md](ROADMAP.md) for detailed roadmap to v1.0.

**v0.3.0** (ARM64 Support) - Q1 2025
- ARM64 support (Linux + macOS AAPCS64 ABI)
- AAPCS64 calling convention implementation
- 2000-entry callback trampolines for ARM64
- Cross-compile verified, real hardware testing pending

**v0.5.0** (Usability + Variadic) - Q2 2025
- Builder pattern for CallInterface
  ```go
  lib.Call("func").Arg(...).ReturnInt()
  ```
- Platform-specific struct alignment (Windows `#pragma pack`)
- **Variadic function support** (printf, sprintf, etc.)
  - AL register handling (System V)
  - Float→GP duplication (Win64)
- Windows ARM64 (experimental)

**v0.8.0** (Advanced Features) - Q4 2025
- Codegen tool (`goffi-gen`) - JSON intermediate format
  ```bash
  goffi-gen --input=api.json --output=bindings.go
  ```
- Struct builder API
- Performance optimizations (JIT stub generation?)
- Thread-local storage (TLS) handling

**v1.0.0** (Stable Release) - Q1 2026
- API stability guarantee (SemVer 2.0)
- Security audit
- Reference implementations (WebGPU, Vulkan, SQLite)
- Comprehensive documentation (book-style guide)
- Performance benchmarks published
- Support policy (LTS for v1.x)

---

[Unreleased]: https://github.com/go-webgpu/goffi/compare/v0.6.9...HEAD
[0.6.9]: https://github.com/go-webgpu/goffi/compare/v0.6.8...v0.6.9
[0.6.8]: https://github.com/go-webgpu/goffi/compare/v0.6.7...v0.6.8
[0.6.7]: https://github.com/go-webgpu/goffi/compare/v0.6.6...v0.6.7
[0.6.6]: https://github.com/go-webgpu/goffi/compare/v0.6.5...v0.6.6
[0.6.5]: https://github.com/go-webgpu/goffi/compare/v0.6.4...v0.6.5
[0.6.4]: https://github.com/go-webgpu/goffi/compare/v0.6.3...v0.6.4
[0.6.3]: https://github.com/go-webgpu/goffi/compare/v0.6.2...v0.6.3
[0.6.2]: https://github.com/go-webgpu/goffi/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/go-webgpu/goffi/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/go-webgpu/goffi/compare/v0.5.6...v0.6.0
[0.5.6]: https://github.com/go-webgpu/goffi/compare/v0.5.5...v0.5.6
[0.5.5]: https://github.com/go-webgpu/goffi/compare/v0.5.4...v0.5.5
[0.5.4]: https://github.com/go-webgpu/goffi/compare/v0.5.3...v0.5.4
[0.5.3]: https://github.com/go-webgpu/goffi/compare/v0.5.2...v0.5.3
[0.5.2]: https://github.com/go-webgpu/goffi/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/go-webgpu/goffi/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/go-webgpu/goffi/compare/v0.4.2...v0.5.0
[0.4.2]: https://github.com/go-webgpu/goffi/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/go-webgpu/goffi/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/go-webgpu/goffi/compare/v0.3.9...v0.4.0
[0.3.9]: https://github.com/go-webgpu/goffi/compare/v0.3.8...v0.3.9
[0.3.8]: https://github.com/go-webgpu/goffi/compare/v0.3.7...v0.3.8
[0.3.7]: https://github.com/go-webgpu/goffi/compare/v0.3.6...v0.3.7
[0.3.6]: https://github.com/go-webgpu/goffi/compare/v0.3.5...v0.3.6
[0.3.5]: https://github.com/go-webgpu/goffi/compare/v0.3.4...v0.3.5
[0.3.4]: https://github.com/go-webgpu/goffi/compare/v0.3.3...v0.3.4
[0.3.3]: https://github.com/go-webgpu/goffi/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/go-webgpu/goffi/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/go-webgpu/goffi/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/go-webgpu/goffi/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/go-webgpu/goffi/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/go-webgpu/goffi/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/go-webgpu/goffi/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/go-webgpu/goffi/releases/tag/v0.1.0

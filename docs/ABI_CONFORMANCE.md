# ABI conformance

How closely goffi's calls match what a C compiler does, and how that is checked. The reference is the C compiler on each platform, not this document. When the two disagree, goffi is wrong.

## How it is checked

`TestABIConformance_Generated` (`ffi/abi_conformance_e2e_test.go`, generator in `ffi/abigen_test.go`) generates C types and functions, compiles them with every C compiler it finds for the architecture, and calls them through goffi:

- **Layout:** goffi's size and alignment for each generated struct against `sizeof` and `_Alignof`.
- **Calls from Go:** each function copies its arguments into a buffer and returns a byte pattern. The test compares the bytes, skipping padding, and checks that each narrow integer argument arrived widened to 32 bits.
- **Variadic calls:** arguments after the `...` are read back with `va_arg`.
- **Callbacks:** C fills each argument with a pattern and calls a Go function, which records what it got and returns a pattern that C stores.
- **Corpus:** `ffi/testdata/abi_corpus.txt` keeps every generated case that once failed and runs it on every run.

Calls run in a child process, so a crash fails one case. A signature goffi refuses for a documented reason counts as unsupported, not failed.

```bash
go test -run TestABIConformance ./ffi                     # seed 1, 400 functions
GOFFI_ABI_SEED=random GOFFI_ABI_CASES=2000 go test -run TestABIConformance -v ./ffi
GOFFI_ABI_REPORT=report.md go test -run TestABIConformance ./ffi   # the tables below
```

A failure prints the seed and case that reproduce it; `GOFFI_ABI_KEEP=<dir>` keeps the C source. A new failure goes into the corpus with its fix.

### Against libffi

`internal/libffitest` checks goffi against libffi instead of a compiler, with no compile step, so it runs as a Go fuzz test. Each case builds one signature as a goffi descriptor and as a libffi type, and goffi calls a libffi closure of it:

- **Layout:** goffi's struct size and alignment against libffi's.
- **Calls:** the closure records the arguments as libffi decodes them, and returns a byte pattern. The test compares both, skipping padding. Variadic calls are included.

libffi lays out every struct at natural alignment, so packed and `aligned(16)` structs stay with the compiler test above. The libffi closure doesn't call back into goffi, so callbacks aren't covered here either.

It needs cgo and libffi (`libffi-dev`), builds only with `-tags goffi_libffi`, and links with the internal linker: goffi can't yet be linked with the external one (#72).

cgo and libffi are test tools here, not dependencies of goffi:

- **Kept out of the library:** cgo lives only in the test-only packages `internal/libffitest` and `internal/libffisuite` (with its shim), each behind a build tag. It is never compiled into goffi or into a program that imports goffi, and goffi's own packages stay cgo-free.
- **Same call path:** goffi already supports `CGO_ENABLED=1`, and a call takes the same path either way. Only the runtime's thread setup differs (`runtime/cgo` instead of goffi's `internal/fakecgo`), and the regular suite runs with cgo off and on.
- **An independent reference:** libffi is a separate implementation of the same ABIs, used by CPython's ctypes among others. When goffi and libffi agree, that is evidence both are right; when they disagree, the C compiler decides.

```bash
CGO_ENABLED=1 go test -tags goffi_libffi -ldflags=-linkmode=internal -run TestLibffiRandom ./internal/libffitest
CGO_ENABLED=1 go test -tags goffi_libffi -ldflags=-linkmode=internal -run '^$' -fuzz FuzzLibffi ./internal/libffitest
```

CI runs `TestLibffiRandom` with 20,000 cases on the Linux amd64 and arm64 runners.

### libffi's own test suite

`internal/libffisuite` runs libffi's test suite (`testdata/libffi`: `libffi.call`, `libffi.closures` and `libffi.bhaible` from libffi commit 1a4d0e1, unmodified, MIT) against goffi. `shim/` implements the libffi API the tests use (`ffi_prep_cif`, `ffi_call`, closures, `ffi_get_struct_offsets`) on top of goffi, so each test's calls and closures go through goffi, and the test's own checks and expected output decide the result. Like libffi's, those checks compare with the C compiler: each function is also called directly.

Results on Linux amd64, the same on this branch and on `main`:

| Result | Cases |
|---|---|
| Pass | 261 |
| Fail | 0 |
| Differ from libffi by design | 3: a `void` type of size 0, a 1 GiB struct result, struct nesting past libffi's cap |
| Unsupported by goffi | 85: 71 closures returning a struct, 13 `long double`, 1 closure taking an over-aligned struct |
| Skipped | 39: other architectures, libffi's raw and call-plan APIs, its closure allocator, vector types |

The first difference in `err_bad_size` depends on the ABI. Linux arm64 passes the 1 GiB struct indirectly, so the argument check fails first. On Linux amd64 the argument exceeds the stack limit and the result check fails first. The runner requires the earlier wrapping layout to have been rejected in both cases.

The 388 cases are 227 test files plus bhaible's two files, which run one case at a time (161 cases), as libffi runs them. The suite found no goffi bug: those were in packed, array and padding layouts, which libffi's tests don't cover. Breaking goffi's two-register `double` struct return on purpose made 9 of its tests fail. With struct results for Unix amd64 callbacks (#155), the 71 closure tests that return a struct pass too: 332 pass and none fail.

It needs cgo and a C compiler (not libffi), runs on Linux amd64 and arm64, and builds only with `-tags goffi_libffisuite`. Everything runs in one program built with the internal linker (#72), each test in its own process.

```bash
CGO_ENABLED=1 go test -tags goffi_libffisuite -v ./internal/libffisuite
GOFFI_LIBFFI_ONLY=struct_overaligned,test-call CGO_ENABLED=1 go test -tags goffi_libffisuite -v ./internal/libffisuite
```

## Where it runs

| Platform | In CI | Compilers |
|---|---|---|
| Linux amd64 | yes | gcc, clang |
| Linux arm64 | with #149 | gcc |
| macOS amd64, arm64 | with #150 | Apple clang |
| Windows amd64 | with #151 | clang or gcc from the runner |
| Windows arm64 | with #151, with clang from MSYS2 CLANGARM64 | clang |
| FreeBSD amd64 | with #152 (VM) | cc (clang) |
| NetBSD amd64 | with #152 (VM) | cc (gcc) |
| Linux amd64, musl | yes (Alpine) | gcc |
| Linux arm64, musl | with #149 (Alpine) | gcc |
| FreeBSD, NetBSD arm64 | built and linted only: the VMs are amd64 | — |
| Android arm64 | built only: no arm64 Android runner | — |

## What goffi supports

| C feature | Descriptor | Status |
|---|---|---|
| Integers, `float`, `double`, pointers | predefined descriptors | supported |
| `_Bool` | `UInt8TypeDescriptor`, holding 0 or 1 | supported |
| Structs, natural layout | `StructType` with Size 0: goffi lays it out | supported |
| `__attribute__((packed))`, `#pragma pack(n)` | filled in by hand, or the struct's `Alignment` caps its members (README) | supported |
| `__attribute__((aligned(16)))` structs | filled in by hand with `Alignment: 16` | supported |
| Arrays in structs | one member per element, or one member of the element's kind with the array's size | supported |
| Struct arguments and results of any size | | supported |
| Variadic functions | `PrepareVariadicCallInterface` with promoted types after the `...` | supported; Windows arm64: a struct aligned to more than 8 bytes after the `...` goes where MSVC's `va_arg` reads it, which clang's doesn't (not checked) |
| Callbacks with scalar and struct arguments | `NewCallback` with Go types | supported; Windows: no `float`/`double` |
| Callbacks returning a struct | | **not supported**: `NewCallback` panics |
| `long double`, `_Complex`, `__int128`, unions | no descriptor | **not supported** |

goffi rejects a descriptor that no C type has, with an error rather than a crash: a `nil` or `void` argument, an invalid kind, a size that isn't its kind's or a multiple of it, a struct smaller than its members, an alignment that isn't a power of two, and (with #147) structs that contain themselves or nest more than 256 deep.

### Limits

| Platform | Limit | Error |
|---|---|---|
| Linux, macOS, BSD arm64 | 56 bytes of stack arguments (7 words) | `ErrTooManyArguments` |
| Windows amd64 | 42 argument slots (registers and stack) | `ErrTooManyArguments` |
| System V amd64 | 64 KiB of stack arguments | error from `PrepareCallInterface` |
| All | 2000 callbacks for the life of the program | `NewCallback` panics |

## Results

Generated with `GOFFI_ABI_REPORT`. clang gives the same numbers as gcc on Linux amd64. The other platforms' results come from their CI runs.

**On the other platforms,** seed 1 has no failures with #146 and #158. The first runs on arm64 and Windows found:

- **arm64:** structs of 16 bytes or less passed with the wrong alignment on every OS (#158).
- **arm64:** a padded float-only struct treated as an HFA (#146).
- **Windows arm64:** variadic calls passing floating-point values in V registers (#158).

Each of these bugs has a case in the corpus.

#### linux/amd64, gcc (GCC) 16.2.1 20261029 (Red Hat 16.2.1-3)

Seed 1, 400 functions: 0 fail, 9 unsupported.

| Feature | Cases | Fail | Unsupported |
|---|---:|---:|---:|
| #pragma pack | 223 | 0 | 0 |
| _Bool arg | 80 | 0 | 2 |
| _Bool result | 14 | 0 | 0 |
| aligned(16) struct | 53 | 0 | 0 |
| array member | 264 | 0 | 3 |
| callback | 59 | 0 | 9 |
| callback struct arg | 42 | 0 | 6 |
| callback struct result | 9 | 0 | 9 |
| capped descriptor | 224 | 0 | 0 |
| flat array member | 279 | 0 | 7 |
| float member | 297 | 0 | 7 |
| more than 6 args | 188 | 0 | 3 |
| narrow int arg | 225 | 0 | 0 |
| nested struct | 273 | 0 | 6 |
| packed | 223 | 0 | 0 |
| scalar result | 182 | 0 | 0 |
| struct arg | 331 | 0 | 6 |
| struct arg > 16 B | 289 | 0 | 4 |
| struct result | 151 | 0 | 9 |
| struct result > 16 B | 113 | 0 | 7 |
| variadic | 40 | 0 | 0 |
| variadic struct arg | 30 | 0 | 0 |
| void result | 67 | 0 | 0 |

Unsupported: 9 × `NewCallback: ffi: unsupported callback return type: struct`

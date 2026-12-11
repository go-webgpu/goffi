# goffi on musl / Alpine

A default goffi binary (`CGO_ENABLED=0`) runs on Alpine and other musl systems as it is, once the ELF interpreter names the musl loader. Nothing about goffi's imports needs to change.

## The symptom

A binary cross-built on a glibc system records `PT_INTERP = /lib64/ld-linux-x86-64.so.2` (amd64) or `/lib/ld-linux-aarch64.so.1` (arm64). On Alpine that file does not exist, so `execve` fails — and the error misleadingly talks about the binary itself:

```
sh: ./app: No such file or directory
```

## The fix

Either build natively on Alpine (Go's linker then picks the musl interpreter by itself), or point the interpreter at the musl loader when cross-building:

```bash
# Cross-build on a glibc host
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -ldflags="-I /lib/ld-musl-x86_64.so.1" -o app .

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -ldflags="-I /lib/ld-musl-aarch64.so.1" -o app .
```

`-I` is an ordinary Go linker flag; merge it with your own `-ldflags` (`-X`, `-s -w`, …) into a single value. Test binaries take the same flag: `go test -ldflags="-I /lib/ld-musl-<arch>.so.1"`.

## Why `DT_NEEDED` needs no change

A goffi binary also records `DT_NEEDED` entries `libc.so.6`, `libdl.so.2`, `libpthread.so.0` (and `libm.so.6` when floating-point calls pull it in). musl's dynamic loader treats every name of the form `lib` + `c`, `pthread`, `rt`, `m`, `dl`, `util` or `xnet` + `.` as a reserved alias of itself and resolves it to the musl libc object (`ldso/dynlink.c`, "Catch and block attempts to reload the implementation itself"). No file lookup happens for those names, so the glibc SONAMEs are harmless.

Two consequences worth knowing:

- **Path-qualified names are not reserved.** `dlopen("/lib/x86_64-linux-gnu/libc.so.6")` skips the reserved-name rule and fails unless that exact file exists. Use the bare names.
- **glibc-built shared objects may not load on musl at all** when they use GNU IFUNC symbols (musl does not implement them; for example Ubuntu's `libz.so.1` fails with `Error relocating … crc32_z: symbol not found`). Libraries installed by `apk` are musl-built and load fine. This is a property of musl, not of goffi.

## What the tests pin

`ffi/musl_interp_test.go` builds `cmd/musl-probe` for linux/amd64 and linux/arm64 twice — without flags and with `-ldflags=-I` — and asserts:

- the default build names the glibc interpreter (the negative control: if `-I` were ignored, the musl case would prove nothing);
- the `-I` build names `/lib/ld-musl-<arch>.so.1`;
- every `DT_NEEDED` entry matches musl's reserved-name rule — a future import with a non-reserved SONAME fails CI instead of failing at startup on Alpine;
- no Darwin-only import (`pthread_get_stacksize_np`) leaks into the Linux binary.

`cmd/musl-probe` is the runtime half: it loads the reserved names, calls `sqrt`/`strlen`/`getpid`, captures errno from a failing `open`, runs a `qsort` callback, loads a non-reserved SONAME (`libz.so.1`), asserts thread growth through fakecgo while goroutines block in `usleep`, and hammers the call path from 64 goroutines. The `musl-alpine` CI job runs it inside `alpine:3.24` on native amd64 and arm64 runners — through the kernel's interpreter resolver, with a negative control requiring the default build to fail to start there.

## What is not covered

- `CGO_ENABLED=1` and external linking: there the interpreter and libc come from the C toolchain; goffi's cgo mode has its own limitations ([#72](https://github.com/go-webgpu/goffi/issues/72)).
- Binaries whose other packages add non-reserved SONAMEs: the check above runs on goffi's own probe; run `readelf -d` on your final binary if you link other dynamic imports.
- `-race`: requires cgo and external linking, so it is not available for goffi on Linux yet.

## History

The first version of this work ([#87](https://github.com/go-webgpu/goffi/pull/87) by [@unxed](https://github.com/unxed)) assumed the glibc SONAMEs had to be rewritten and introduced a `goffi_musl` build tag with separate symbol tables. The review of that approach showed the loader already handles the SONAMEs, and the tag was dropped in favour of the interpreter-only fix; the probe and the script are based on that original work.

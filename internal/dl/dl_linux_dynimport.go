// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build linux && !android && !(cgo && goffi_cgo_dl) && !goffi_static

package dl

// Link to libdl.so.2 functions using cgo_import_dynamic, for the JMP stubs in
// dl_stubs_unix.s and dl_stubs_arm64.s: the default profile, with or without
// cgo. Only the internal linker resolves the stubs, so a CGO_ENABLED=1 build
// that links externally (#72) needs -tags goffi_cgo_dl, under which
// dl_linux_cgo.go calls dlopen through cgo instead.
//
// Note on glibc >= 2.34: libdl.so.2 is a stub (an empty .so with a versioned
// symlink to libc.so.6). dlopen/dlsym/dlerror/dlclose all live in libc.so.6
// itself. We still ask the dynamic linker for "libdl.so.2" because
//   (a) the stub exists on every glibc release shipped with that version, so
//       SONAME-based lookups keep working, and
//   (b) older glibc (< 2.34) and musl still ship the real libdl.so.2.
// Either way, ld.so resolves the symbols via the normal scope rules and the
// caller never has to care which .so they ended up in.

//go:cgo_import_dynamic goffi_dlopen dlopen "libdl.so.2"
//go:cgo_import_dynamic goffi_dlsym dlsym "libdl.so.2"
//go:cgo_import_dynamic goffi_dlerror dlerror "libdl.so.2"
//go:cgo_import_dynamic goffi_dlclose dlclose "libdl.so.2"

// Force dependency on libdl.so.2
//go:cgo_import_dynamic _ _ "libdl.so.2"

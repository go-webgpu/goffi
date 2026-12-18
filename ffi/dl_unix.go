//go:build ((linux && !android) || freebsd || netbsd) && (amd64 || arm64) && !goffi_static

// Unix library loading via dlopen - OUR OWN implementation (NO dependencies!)
//
// Status: ✅ FULLY WORKING
// ✅ syscall6 (internal/syscall) - Core C function calls (~30ns overhead)
// ✅ Dlopen (internal/dl) - Library loading via runtime.cgocall
// ✅ Dlsym (internal/dl) - Symbol resolution via 4-layer architecture
// ✅ Dlclose (internal/dl) - no-op: libraries stay loaded (see FreeLibrary)
//
// Architecture: Four-layer approach using runtime.cgocall + JMP stubs
// See docs/dev/LINUX_FFI_IMPLEMENTATION.md for technical details.

package ffi

import (
	"fmt"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/dl"
)

// RTLD constants from <dlfcn.h> for dynamic library loading.
const (
	// RTLD_NOW resolves all symbols when loading the library (recommended).
	RTLD_NOW = dl.RTLD_NOW

	// RTLD_GLOBAL makes symbols available for subsequently loaded libraries.
	RTLD_GLOBAL = dl.RTLD_GLOBAL
)

// LoadLibrary loads a shared library using dlopen.
//
// This function loads the specified shared library and returns a handle for use
// with GetSymbol. The library is loaded with RTLD_NOW|RTLD_GLOBAL flags.
//
// Parameters:
//   - name: Path to the shared library (e.g., "libm.so.6", "/usr/lib/libGL.so.1")
//
// Returns:
//   - Handle to the loaded library (use with GetSymbol and FreeLibrary)
//   - Error if loading fails
//
// Example:
//
//	handle, err := ffi.LoadLibrary("libm.so.6")
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer ffi.FreeLibrary(handle)
//
// FreeLibrary does not unload the library on this platform; pair the two
// calls anyway so the code stays correct on Windows.
func LoadLibrary(name string) (unsafe.Pointer, error) {
	if err := checkCName("load", name); err != nil {
		return nil, err
	}
	if err := checkCgoRuntime(); err != nil {
		return nil, &LibraryError{Operation: "load", Name: name, Err: err}
	}
	handle, err := dl.Dlopen(name, RTLD_NOW|RTLD_GLOBAL)
	if err != nil {
		return nil, &LibraryError{
			Operation: "load",
			Name:      name,
			Err:       err,
		}
	}

	//nolint:govet // handle is a dlopen result (non-Go memory); double-indirection per go.dev/issue/58625
	return *(*unsafe.Pointer)(unsafe.Pointer(&handle)), nil
}

// GetSymbol retrieves a function pointer from a loaded library using dlsym.
//
// This function looks up a symbol (function or variable) in the loaded library
// and returns its address for use with CallFunction.
//
// Parameters:
//   - handle: Library handle from LoadLibrary
//   - name: Name of the symbol to retrieve (e.g., "sqrt", "glClear")
//
// Returns:
//   - Function pointer (use with CallFunction)
//   - Error if symbol not found or lookup fails
//
// Example:
//
//	sqrtPtr, err := ffi.GetSymbol(handle, "sqrt")
//	if err != nil {
//	    log.Fatal(err)
//	}
//
// Note: The returned pointer is only valid while the library remains loaded.
func GetSymbol(handle unsafe.Pointer, name string) (unsafe.Pointer, error) {
	if err := checkCName("symbol", name); err != nil {
		return nil, err
	}
	if err := checkCgoRuntime(); err != nil {
		return nil, &LibraryError{Operation: "symbol", Name: name, Err: err}
	}
	fnPtr, err := dl.Dlsym(uintptr(handle), name)
	if err != nil {
		return nil, &LibraryError{
			Operation: "symbol",
			Name:      name,
			Err:       err,
		}
	}

	if fnPtr == 0 {
		return nil, &LibraryError{
			Operation: "symbol",
			Name:      name,
			Err:       fmt.Errorf("symbol not found"),
		}
	}

	//nolint:govet // fnPtr is a dlsym result (non-Go memory); double-indirection per go.dev/issue/58625
	return *(*unsafe.Pointer)(unsafe.Pointer(&fnPtr)), nil
}

// FreeLibrary releases a library handle returned by LoadLibrary.
//
// On Linux, macOS, FreeBSD and NetBSD the library currently stays loaded for
// the life of the process: FreeLibrary does not call dlclose, so function
// pointers and callbacks into the library stay valid (as on Android, where
// goffi loads with RTLD_NODELETE). Calling it keeps code portable to Windows,
// where it calls FreeLibrary and the library may be unloaded.
//
// Parameters:
//   - handle: Library handle from LoadLibrary (can be nil)
//
// Returns:
//   - nil (the library is not unloaded on this platform)
//
// Example:
//
//	handle, err := ffi.LoadLibrary("libm.so.6")
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer ffi.FreeLibrary(handle)
//
// Safety:
//   - Portable code must not use function pointers obtained from this library
//     after FreeLibrary (Windows unloads it)
//   - Safe to call with nil handle (returns nil without error)
func FreeLibrary(handle unsafe.Pointer) error {
	if handle == nil {
		return nil // Allow nil handle for convenience
	}

	err := dl.Dlclose(uintptr(handle))
	if err != nil {
		return &LibraryError{
			Operation: "free",
			Name:      "<library handle>",
			Err:       err,
		}
	}
	return nil
}

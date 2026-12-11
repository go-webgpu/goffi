package ffi

import "errors"

// ErrStaticBuild is returned by LoadLibrary / GetSymbol / FreeLibrary when the
// binary was built with -tags goffi_static. That profile removes all
// //go:cgo_import_dynamic directives so the Go internal linker can emit a
// fully static ELF; dynamic library loading is intentionally unavailable.
//
// Use errors.Is(err, ErrStaticBuild) or unwrap through *LibraryError.
var ErrStaticBuild = errors.New("goffi: dynamic loading unavailable in static build (-tags goffi_static)")

// ErrNoCgoRuntime is returned by LoadLibrary, GetSymbol and CallFunction when
// the binary was built with -tags nofakecgo but no package in it provides the
// cgo runtime. The tag drops goffi's own fakecgo for a binary that gets one
// from another package (purego); without one, runtime.cgocall would die with
// "fatal error: cgocall unavailable" on the first call.
//
// It is defined in every build so code can always refer to it, but only a
// nofakecgo build returns it. Use errors.Is(err, ErrNoCgoRuntime); for
// LoadLibrary and GetSymbol it is wrapped in *LibraryError.
var ErrNoCgoRuntime = errors.New("goffi: built with -tags nofakecgo, but no package in the binary provides " +
	"the cgo runtime (import github.com/ebitengine/purego, or drop the tag)")

// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"errors"
	"unsafe"
)

// ClosureFunc handles a call to a function pointer made by NewClosure, as a
// libffi closure's function does. args[i] points to a copy of argument i,
// laid out as the CallInterface's ArgTypes[i] describes. ret points to room
// for the result, at least 8 bytes and as large as ReturnType: the function
// stores the result there, as many bytes as ReturnType's size (or a whole
// 8-byte word for an integer, as libffi's ffi_arg). Neither pointer may be
// kept after the function returns.
type ClosureFunc func(ret unsafe.Pointer, args []unsafe.Pointer)

// ErrClosureUnsupported is returned by NewClosure on platforms where it is
// not implemented yet: everywhere but Unix amd64.
var ErrClosureUnsupported = errors.New("ffi: NewClosure is not supported on this platform")

// ErrCallbackLimit is returned by NewClosure when the 2000 callbacks that
// NewCallback and NewClosure share are all in use.
var ErrCallbackLimit = errors.New("ffi: callback limit reached (2000 callbacks maximum)")

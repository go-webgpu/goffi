// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"slices"
	"syscall"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// PreparedCall is a call interface made ready for many calls, such as a
// binding's per-frame or per-draw functions. Its Call behaves exactly like
// CallFunction with the same call interface.
//
// Built with -tags goffi_jit, NewPreparedCall also compiles a call bridge
// when every argument and the result are scalars (integers, floats,
// doubles, pointers, or a void result) on linux and darwin (amd64 and
// arm64) and windows/amd64: machine code for that one signature that skips
// the generic argument packing. A call that cannot use the bridge, and every
// call in a default build, takes CallFunction's path. See docs/JIT.md.
type PreparedCall struct {
	cif    types.CallInterface
	bridge bridge
}

// NewPreparedCall returns cif ready for calls through Call. It keeps its own
// copy of cif, so later changes to cif do not affect it.
//
// It returns an *InvalidCallInterfaceError when cif or its return type is
// nil, or when a struct result of a CallInterface not filled by
// PrepareCallInterface has no Size or Alignment.
func NewPreparedCall(cif *types.CallInterface) (*PreparedCall, error) {
	if cif == nil {
		return nil, &InvalidCallInterfaceError{Field: "cif", Reason: "must not be nil", Index: -1}
	}
	prepared, err := callInterfaceForCall(cif)
	if err != nil {
		return nil, err
	}
	p := &PreparedCall{cif: *prepared}
	p.cif.ArgTypes = slices.Clone(prepared.ArgTypes)
	p.bridge = compileBridge(&p.cif)
	return p, nil
}

// Call calls fn with the arguments in avalue and stores the result in
// rvalue, as CallFunction does; the same rules for rvalue, avalue and
// errno apply.
func (p *PreparedCall) Call(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) (syscall.Errno, error) {
	if fn != nil && len(avalue) == len(p.cif.ArgTypes) {
		if errno, ok := p.bridge.call(fn, rvalue, avalue); ok {
			return syscall.Errno(errno), nil
		}
	}
	return call(&p.cif, fn, rvalue, avalue)
}

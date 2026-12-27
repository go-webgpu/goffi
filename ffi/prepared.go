// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"slices"
	"syscall"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

// PreparedCall is a call interface made ready for many calls, such as a
// binding's per-frame or per-draw functions. Its Call behaves exactly like
// CallFunction with the same call interface.
//
// When every argument is a scalar (an integer, float, double or pointer),
// NewPreparedCall works out where each one goes once, so that Call only
// stores the values. Other calls take CallFunction's path.
type PreparedCall struct {
	cif     types.CallInterface
	plan    arch.Plan
	errnoFn uintptr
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
	if planner, ok := arch.Registry.Caller.(arch.Planner); ok && checkCgoRuntime() == nil {
		p.plan = planner.Plan(&p.cif)
		p.errnoFn = gosyscall.ErrnoFnAddr()
	}
	return p, nil
}

// Call calls fn with the arguments in avalue and stores the result in
// rvalue, as CallFunction does; the same rules for rvalue, avalue and
// errno apply.
func (p *PreparedCall) Call(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) (syscall.Errno, error) {
	if p.plan != nil && fn != nil && len(avalue) == len(p.cif.ArgTypes) &&
		(rvalue != nil || p.cif.Flags&types.ReturnViaPointer == 0) {
		errno, err := p.plan.Execute(fn, rvalue, avalue, p.errnoFn)
		return syscall.Errno(errno), err
	}
	return CallFunction(&p.cif, fn, rvalue, avalue)
}

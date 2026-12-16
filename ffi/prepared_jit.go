// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit

package ffi

import (
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/internal/jit"
	gosyscall "github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

type bridge struct{ code *jit.Code }

// compileBridge returns a bridge for cif, or none when cif needs the generic
// path or the platform runs no bridges.
func compileBridge(cif *types.CallInterface) bridge {
	c, ok := arch.Registry.Caller.(arch.Compiler)
	if !ok || checkCgoRuntime() != nil {
		return bridge{}
	}
	code := c.BridgeCode(cif)
	if code == nil {
		return bridge{}
	}
	return bridge{jit.Install(code)}
}

// call calls fn through b and reports false, without calling it, when b
// cannot run.
func (b bridge) call(fn, rvalue unsafe.Pointer, avalue []unsafe.Pointer) (uintptr, bool) {
	if b.code == nil {
		return 0, false
	}
	return jit.Call(b.code, fn, rvalue, avalue, gosyscall.ErrnoFnAddr())
}

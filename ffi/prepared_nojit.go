// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build !goffi_jit

package ffi

import (
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

type bridge struct{}

func compileBridge(*types.CallInterface) bridge { return bridge{} }

func (bridge) call(unsafe.Pointer, unsafe.Pointer, []unsafe.Pointer) (uintptr, bool) { return 0, false }

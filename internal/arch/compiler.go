// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build goffi_jit

package arch

import "github.com/go-webgpu/goffi/types"

// Compiler is implemented by architectures that compile call bridges.
// BridgeCode returns the machine code of a bridge for cif's signature, which
// package jit installs, or nil when cif needs the generic call path.
type Compiler interface {
	BridgeCode(cif *types.CallInterface) []byte
}

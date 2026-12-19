// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd)

package amd64

import "github.com/go-webgpu/goffi/types"

const probeMaxArgs = 17

// probeLocations returns, for each argument, the probe slot that holds it,
// and whether the stack arguments fit in what the probe records.
func probeLocations(cif *types.CallInterface) (locs [][]int, fits bool) {
	locs = make([][]int, len(cif.ArgTypes))
	var alloc SysVAllocator
	for i, t := range cif.ArgTypes {
		switch reg, sse, word := alloc.placeScalar(t); {
		case reg < 0:
			if word >= 16 {
				return nil, false
			}
			locs[i] = []int{probeStack + word}
		case sse:
			locs[i] = []int{probeXMM + reg}
		default:
			// RDI, RSI, RDX, RCX, R8 and R9 are probe slots 0 to 5.
			locs[i] = []int{reg}
		}
	}
	return locs, true
}

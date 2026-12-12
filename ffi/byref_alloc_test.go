// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux || darwin || freebsd || windows) && arm64) || (windows && amd64)

package ffi

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/types"
)

// TestStructByReferenceDoesNotAllocate checks that a struct the ABI passes as
// a pointer to a caller-owned copy (AAPCS64 above 16 bytes, Win64 at any size
// but 1, 2, 4 or 8) is copied without a heap allocation per call, and that two
// such arguments in one call each get their own copy.
func TestStructByReferenceDoesNotAllocate(t *testing.T) {
	requireStructLib(t)
	sizes := []int{17, 24, 32}
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		sizes = []int{3, 12, 24, 32}
	}
	for _, n := range sizes {
		t.Run(fmt.Sprintf("%dB", n), func(t *testing.T) {
			sym, err := GetSymbol(structTestLib, fmt.Sprintf("take_bytes%d", n))
			if err != nil {
				t.Fatal(err)
			}
			var cif types.CallInterface
			if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
				[]*types.TypeDescriptor{bytesStruct(n)}); err != nil {
				t.Fatal(err)
			}
			val := bytesPattern(n, uint8(n*3+1))
			want := bytesHash(val)
			avalue := []unsafe.Pointer{unsafe.Pointer(&val[0])}
			var got int64
			allocs := testing.AllocsPerRun(200, func() {
				if _, err := CallFunction(&cif, sym, unsafe.Pointer(&got), avalue); err != nil {
					t.Fatal(err)
				}
			})
			if got != want {
				t.Errorf("take_bytes%d = %d, want %d", n, got, want)
			}
			if allocs != 0 {
				t.Errorf("take_bytes%d: %v allocations per call, want 0", n, allocs)
			}
		})
	}

	t.Run("two", func(t *testing.T) {
		sym, err := GetSymbol(structTestLib, "take_two_bytes24")
		if err != nil {
			t.Fatal(err)
		}
		var cif types.CallInterface
		if err := PrepareCallInterface(&cif, types.DefaultCall, types.SInt64TypeDescriptor,
			[]*types.TypeDescriptor{bytesStruct(24), bytesStruct(24)}); err != nil {
			t.Fatal(err)
		}
		a, b := bytesPattern(24, 5), bytesPattern(24, 99)
		want := bytesHash(a)*1000003 + bytesHash(b)
		avalue := []unsafe.Pointer{unsafe.Pointer(&a[0]), unsafe.Pointer(&b[0])}
		var got int64
		allocs := testing.AllocsPerRun(200, func() {
			if _, err := CallFunction(&cif, sym, unsafe.Pointer(&got), avalue); err != nil {
				t.Fatal(err)
			}
		})
		if got != want {
			t.Errorf("take_two_bytes24 = %d, want %d", got, want)
		}
		if allocs != 0 {
			t.Errorf("take_two_bytes24: %v allocations per call, want 0", allocs)
		}
	})
}

func bytesHash(b []byte) int64 {
	var h int64
	for _, c := range b {
		h = h*31 + int64(c)
	}
	return h
}

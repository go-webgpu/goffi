// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build amd64 && (linux || darwin || freebsd || netbsd)

package ffi

import (
	"testing"
	"time"

	"github.com/go-webgpu/goffi/types"
)

// A hand-built descriptor whose member declares a size far beyond its struct
// is rejected at once. The System V classification once expanded a scalar
// member into Size/alignment elements, so a 16-byte struct with a member of
// Size 1<<40 kept PrepareCallInterface busy indefinitely; the classifier
// itself is tested in internal/arch/amd64.
func TestPrepareCallInterface_OversizedMemberReturnsPromptly(t *testing.T) {
	for _, kind := range []types.TypeKind{types.UInt8Type, types.FloatType, types.UInt32Type} {
		member := func() *types.TypeDescriptor {
			return &types.TypeDescriptor{Size: 1 << 40, Alignment: 1, Kind: kind}
		}
		cases := map[string]func() error{
			"argument": func() error {
				st := &types.TypeDescriptor{Size: 16, Alignment: 1, Kind: types.StructType,
					Members: []*types.TypeDescriptor{member()}}
				var cif types.CallInterface
				return PrepareCallInterface(&cif, types.DefaultCall, types.VoidTypeDescriptor,
					[]*types.TypeDescriptor{st})
			},
			"result": func() error {
				st := &types.TypeDescriptor{Size: 16, Alignment: 1, Kind: types.StructType,
					Members: []*types.TypeDescriptor{member()}}
				var cif types.CallInterface
				return PrepareCallInterface(&cif, types.DefaultCall, st, nil)
			},
		}
		for name, prepare := range cases {
			done := make(chan error, 1)
			go func() { done <- prepare() }()
			select {
			case err := <-done:
				if err == nil {
					t.Errorf("kind %d, %s: PrepareCallInterface accepted a member larger than its struct", kind, name)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("kind %d, %s: PrepareCallInterface did not return within 5s", kind, name)
			}
		}
	}
}

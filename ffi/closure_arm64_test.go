// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

//go:build ((linux && !android) || darwin || freebsd || netbsd) && arm64

package ffi

import (
	"reflect"
	"strings"
	"structs"
	"testing"

	archarm64 "github.com/go-webgpu/goffi/internal/arch/arm64"
	"github.com/go-webgpu/goffi/types"
)

func TestDescriptorOf(t *testing.T) {
	if d, err := descriptorOf(reflect.TypeFor[bool]()); err != nil || d != types.UInt8TypeDescriptor {
		t.Errorf("bool: got %v, %v; want UInt8TypeDescriptor", d, err)
	}

	// structs.HostLayout takes no space and is left out.
	d, err := descriptorOf(reflect.TypeFor[struct {
		_ structs.HostLayout
		x float32
	}]())
	if err != nil || len(d.Members) != 1 || d.Members[0] != types.FloatTypeDescriptor {
		t.Errorf("HostLayout + float32: got %+v, %v; want one float member", d, err)
	}

	// An array field is one member per element, so [4]float32 is an HFA.
	d, err = descriptorOf(reflect.TypeFor[struct{ a [4]float32 }]())
	if err != nil || len(d.Members) != 4 || d.Size != 16 || d.Alignment != 4 {
		t.Fatalf("[4]float32: got %+v, %v; want 4 float members, size 16, alignment 4", d, err)
	}
	for i, m := range d.Members {
		if m != types.FloatTypeDescriptor {
			t.Errorf("[4]float32: member %d is %+v", i, m)
		}
	}
	if n, elem, inMemory := archarm64.ReturnLayout(d); n != 4 || elem != 4 || inMemory {
		t.Errorf("[4]float32: ReturnLayout = (%d, %d, %v), want (4, 4, false)", n, elem, inMemory)
	}

	// An array of structs is one struct member per element.
	d, err = descriptorOf(reflect.TypeFor[struct{ a [2]struct{ x, y float32 } }]())
	if err != nil || len(d.Members) != 2 || d.Members[0].Kind != types.StructType || d.Members[1].Kind != types.StructType {
		t.Errorf("[2]struct{x, y float32}: got %+v, %v; want two struct members", d, err)
	}

	if _, err := descriptorOf(reflect.TypeFor[struct{ s string }]()); err == nil || !strings.Contains(err.Error(), "field of kind string") {
		t.Errorf("string field: got %v, want an error naming the kind", err)
	}
}

func TestNewCallback_RejectsNonCStruct(t *testing.T) {
	defer func() {
		r, _ := recover().(string)
		if !strings.Contains(r, "unsupported callback struct") {
			t.Errorf("panic = %q, want an unsupported callback struct", r)
		}
	}()
	NewCallback(func(struct{ s string }) {})
}
